package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Postgres struct {
	pool *pgxpool.Pool
}

func NewPostgres(ctx context.Context, dsn string) (*Postgres, error) {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("postgres: parse dsn: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, fmt.Errorf("postgres: connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping: %w", err)
	}
	return &Postgres{pool: pool}, nil
}

func (p *Postgres) Close() {
	p.pool.Close()
}

func (p *Postgres) Save(ctx context.Context, snapshot Snapshot) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("postgres: begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, sandbox := range snapshot.Sandboxes {
		if err := saveSandbox(ctx, tx, sandbox); err != nil {
			return err
		}
	}
	for _, operation := range snapshot.Operations {
		if err := saveOperation(ctx, tx, operation); err != nil {
			return err
		}
	}
	for _, record := range snapshot.Idempotency {
		if _, err := tx.Exec(ctx, `
			INSERT INTO kelivela.idempotency
				(tenant_id, subject_id, action, key, digest, resource_kind, resource_id, created_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
			ON CONFLICT (tenant_id, subject_id, action, key)
			DO UPDATE SET digest=EXCLUDED.digest, resource_kind=EXCLUDED.resource_kind,
				resource_id=EXCLUDED.resource_id`,
			record.Tenant, record.Subject, record.Action, record.Key, record.Digest,
			record.ResourceKind, record.ResourceID, record.CreatedAt); err != nil {
			return fmt.Errorf("postgres: save idempotency: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit: %w", err)
	}
	return nil
}

func saveSandbox(ctx context.Context, tx pgx.Tx, sandbox model.Sandbox) error {
	capabilities, err := jsonText(sandbox.Capabilities)
	if err != nil {
		return err
	}
	limits, err := jsonText(sandbox.Limits)
	if err != nil {
		return err
	}
	required, err := jsonText(sandbox.RequiredControls)
	if err != nil {
		return err
	}
	controls, err := optionalJSON(sandbox.Controls)
	if err != nil {
		return err
	}
	problem, err := optionalJSON(sandbox.Error)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO kelivela.sandboxes
			(id, tenant_id, subject_id, state, revision, template_id, template_version,
			 created_at, expires_at, closed_at, capabilities, limits, controls, error,
			 provider_id, creation_token, ttl_seconds, required_controls)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18)
		ON CONFLICT (id) DO UPDATE SET
			state=EXCLUDED.state, revision=EXCLUDED.revision, expires_at=EXCLUDED.expires_at,
			closed_at=EXCLUDED.closed_at, controls=EXCLUDED.controls, error=EXCLUDED.error,
			provider_id=EXCLUDED.provider_id, creation_token=EXCLUDED.creation_token`,
		sandbox.ID, sandbox.Owner.Tenant, sandbox.Owner.Subject, sandbox.State, sandbox.Revision,
		sandbox.TemplateID, sandbox.TemplateVersion, sandbox.CreatedAt, sandbox.ExpiresAt,
		sandbox.ClosedAt, capabilities, limits, controls, problem, sandbox.ProviderID,
		sandbox.CreationToken, sandbox.TTLSeconds, required); err != nil {
		return fmt.Errorf("postgres: save sandbox: %w", err)
	}
	return nil
}

func saveOperation(ctx context.Context, tx pgx.Tx, operation model.Operation) error {
	request, err := jsonText(operation.Request)
	if err != nil {
		return err
	}
	problem, err := optionalJSON(operation.Error)
	if err != nil {
		return err
	}
	var exitCode any
	if operation.ExitCode != nil {
		exitCode = *operation.ExitCode
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO kelivela.operations
			(id, sandbox_id, tenant_id, subject_id, kind, state, revision, stop_evidence,
			 exit_code, stdout, stderr, truncated, error, created_at, updated_at,
			 execution_token, request)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17)
		ON CONFLICT (id) DO UPDATE SET
			state=EXCLUDED.state, revision=EXCLUDED.revision, stop_evidence=EXCLUDED.stop_evidence,
			exit_code=EXCLUDED.exit_code, stdout=EXCLUDED.stdout, stderr=EXCLUDED.stderr,
			truncated=EXCLUDED.truncated, error=EXCLUDED.error, updated_at=EXCLUDED.updated_at`,
		operation.ID, operation.SandboxID, operation.Owner.Tenant, operation.Owner.Subject,
		operation.Kind, operation.State, operation.Revision, operation.StopEvidence, exitCode,
		operation.Stdout, operation.Stderr, operation.Truncated, problem, operation.CreatedAt,
		operation.UpdatedAt, operation.ExecutionToken, request); err != nil {
		return fmt.Errorf("postgres: save operation: %w", err)
	}
	return nil
}

func (p *Postgres) Load(ctx context.Context) (Snapshot, error) {
	sandboxes, err := p.loadSandboxes(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	operations, err := p.loadOperations(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	idempotency, err := p.loadIdempotency(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	return Snapshot{Sandboxes: sandboxes, Operations: operations, Idempotency: idempotency}, nil
}

func (p *Postgres) loadSandboxes(ctx context.Context) ([]model.Sandbox, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, tenant_id, subject_id, state, revision, template_id, template_version,
			created_at, expires_at, closed_at, capabilities, limits, controls, error,
			provider_id, creation_token, ttl_seconds, required_controls
		FROM kelivela.sandboxes ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("postgres: load sandboxes: %w", err)
	}
	defer rows.Close()
	var out []model.Sandbox
	for rows.Next() {
		var sandbox model.Sandbox
		var tenant, subject string
		var capabilities, limits, controls, problem, required sql.NullString
		var expires, closed sql.NullTime
		if err := rows.Scan(&sandbox.ID, &tenant, &subject, &sandbox.State, &sandbox.Revision,
			&sandbox.TemplateID, &sandbox.TemplateVersion, &sandbox.CreatedAt, &expires, &closed,
			&capabilities, &limits, &controls, &problem, &sandbox.ProviderID, &sandbox.CreationToken,
			&sandbox.TTLSeconds, &required); err != nil {
			return nil, fmt.Errorf("postgres: scan sandbox: %w", err)
		}
		if err := unmarshal(capabilities, &sandbox.Capabilities); err != nil {
			return nil, err
		}
		if err := unmarshal(limits, &sandbox.Limits); err != nil {
			return nil, err
		}
		if err := unmarshal(controls, &sandbox.Controls); err != nil {
			return nil, err
		}
		if err := unmarshal(problem, &sandbox.Error); err != nil {
			return nil, err
		}
		if err := unmarshal(required, &sandbox.RequiredControls); err != nil {
			return nil, err
		}
		if expires.Valid {
			value := expires.Time
			sandbox.ExpiresAt = &value
		}
		if closed.Valid {
			value := closed.Time
			sandbox.ClosedAt = &value
		}
		sandbox.Owner = model.Principal{Tenant: tenant, Subject: subject}
		out = append(out, sandbox)
	}
	return out, rows.Err()
}

func (p *Postgres) loadOperations(ctx context.Context) ([]model.Operation, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, sandbox_id, tenant_id, subject_id, kind, state, revision, stop_evidence,
			exit_code, stdout, stderr, truncated, error, created_at, updated_at,
			execution_token, request
		FROM kelivela.operations ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("postgres: load operations: %w", err)
	}
	defer rows.Close()
	var out []model.Operation
	for rows.Next() {
		var operation model.Operation
		var tenant, subject string
		var exitCode sql.NullInt32
		var problem, request sql.NullString
		if err := rows.Scan(&operation.ID, &operation.SandboxID, &tenant, &subject, &operation.Kind,
			&operation.State, &operation.Revision, &operation.StopEvidence, &exitCode,
			&operation.Stdout, &operation.Stderr, &operation.Truncated, &problem,
			&operation.CreatedAt, &operation.UpdatedAt, &operation.ExecutionToken, &request); err != nil {
			return nil, fmt.Errorf("postgres: scan operation: %w", err)
		}
		if exitCode.Valid {
			value := int(exitCode.Int32)
			operation.ExitCode = &value
		}
		if err := unmarshal(problem, &operation.Error); err != nil {
			return nil, err
		}
		if err := unmarshal(request, &operation.Request); err != nil {
			return nil, err
		}
		operation.Owner = model.Principal{Tenant: tenant, Subject: subject}
		out = append(out, operation)
	}
	return out, rows.Err()
}

func (p *Postgres) loadIdempotency(ctx context.Context) ([]Idempotency, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT tenant_id, subject_id, action, key, digest, resource_kind, resource_id, created_at
		FROM kelivela.idempotency ORDER BY tenant_id, subject_id, action, key`)
	if err != nil {
		return nil, fmt.Errorf("postgres: load idempotency: %w", err)
	}
	defer rows.Close()
	var out []Idempotency
	for rows.Next() {
		var record Idempotency
		if err := rows.Scan(&record.Tenant, &record.Subject, &record.Action, &record.Key,
			&record.Digest, &record.ResourceKind, &record.ResourceID, &record.CreatedAt); err != nil {
			return nil, fmt.Errorf("postgres: scan idempotency: %w", err)
		}
		out = append(out, record)
	}
	return out, rows.Err()
}

func jsonText(value any) (string, error) {
	data, err := json.Marshal(value)
	if err != nil {
		return "", fmt.Errorf("postgres: encode json: %w", err)
	}
	return string(data), nil
}

func optionalJSON(value any) (any, error) {
	if value == nil {
		return nil, nil
	}
	return jsonText(value)
}

func unmarshal(value sql.NullString, target any) error {
	if !value.Valid || value.String == "" || value.String == "null" {
		return nil
	}
	if err := json.Unmarshal([]byte(value.String), target); err != nil {
		return fmt.Errorf("postgres: decode json: %w", err)
	}
	return nil
}

func Apply(ctx context.Context, dsn, sql string) error {
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return fmt.Errorf("postgres: parse dsn: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return fmt.Errorf("postgres: connect: %w", err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, sql); err != nil {
		return fmt.Errorf("postgres: apply migration: %w", err)
	}
	return nil
}
