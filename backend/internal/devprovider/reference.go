package devprovider

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/axisvela/kelivela/backend/internal/model"
	"github.com/axisvela/kelivela/backend/internal/provider"
)

type Reference struct {
	mu          sync.Mutex
	creates     atomic.Int64
	executions  atomic.Int64
	destroys    atomic.Int64
	stops       atomic.Int64
	confirmStop *bool
	failCreate  error
	failExecute error
	exitCode    int
	gate        <-chan struct{}
	started     chan struct{}
	files       map[string]map[string]storedFile
	versions    map[string]uint64
	startOnce   sync.Once
}

func (r *Reference) SetCreateFailure(err error) {
	r.mu.Lock()
	r.failCreate = err
	r.mu.Unlock()
}

func (r *Reference) SetExecuteFailure(err error) {
	r.mu.Lock()
	r.failExecute = err
	r.mu.Unlock()
}

func (r *Reference) SetExitCode(code int) {
	r.mu.Lock()
	r.exitCode = code
	r.mu.Unlock()
}

func (r *Reference) GateExecution(gate <-chan struct{}) <-chan struct{} {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.gate = gate
	r.started = make(chan struct{})
	r.startOnce = sync.Once{}
	return r.started
}

func (r *Reference) Create(_ context.Context, req provider.CreateRequest) (provider.Instance, error) {
	r.mu.Lock()
	fail := r.failCreate
	r.mu.Unlock()
	if fail != nil {
		return provider.Instance{}, fail
	}
	r.creates.Add(1)
	providerID := "ref-" + req.SandboxID
	r.mu.Lock()
	if r.files == nil {
		r.files = map[string]map[string]storedFile{}
		r.versions = map[string]uint64{}
	}
	r.files[providerID] = map[string]storedFile{}
	r.versions[providerID] = 0
	r.mu.Unlock()
	return provider.Instance{ProviderID: providerID, Controls: r.Controls()}, nil
}

func (r *Reference) Execute(_ context.Context, req provider.ExecRequest) (provider.ExecResult, error) {
	r.mu.Lock()
	fail, exitCode := r.failExecute, r.exitCode
	r.mu.Unlock()
	if fail != nil {
		return provider.ExecResult{}, fail
	}
	r.waitGate()
	r.executions.Add(1)
	return provider.ExecResult{ExitCode: exitCode, Stdout: strings.Join(req.Argv, " ")}, nil
}

func (r *Reference) waitGate() {
	r.mu.Lock()
	gate, started := r.gate, r.started
	r.mu.Unlock()
	if gate != nil {
		r.startOnce.Do(func() { close(started) })
		<-gate
	}
}

func (r *Reference) Destroy(_ context.Context, req provider.DestroyRequest) error {
	r.destroys.Add(1)
	r.mu.Lock()
	delete(r.files, req.ProviderID)
	delete(r.versions, req.ProviderID)
	r.mu.Unlock()
	return nil
}

func (r *Reference) Creates() int64 {
	return r.creates.Load()
}

func (r *Reference) Executions() int64 {
	return r.executions.Load()
}

func (r *Reference) Destroys() int64 {
	return r.destroys.Load()
}

func (r *Reference) Controls() model.Controls {
	return model.Controls{Network: "deny", Isolation: "none"}
}

func (r *Reference) String() string {
	return fmt.Sprintf("reference(creates=%d,executions=%d,destroys=%d)", r.Creates(), r.Executions(), r.Destroys())
}

func (r *Reference) SetStopConfirmed(confirmed bool) {
	r.mu.Lock()
	r.confirmStop = &confirmed
	r.mu.Unlock()
}

func (r *Reference) Stop(_ context.Context, _ provider.StopRequest) (provider.StopResult, error) {
	r.mu.Lock()
	confirmed := true
	if r.confirmStop != nil {
		confirmed = *r.confirmStop
	}
	r.mu.Unlock()
	r.stops.Add(1)
	return provider.StopResult{Confirmed: confirmed, Evidence: "provider_confirmed"}, nil
}

func (r *Reference) Stops() int64 {
	return r.stops.Load()
}
