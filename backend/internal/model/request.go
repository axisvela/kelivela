package model

type StoredCommandRequest struct {
	SandboxID      string
	Argv           []string
	Dir            string
	TimeoutMS      int64
	MaxOutputBytes int64
}

func CloneStoredCommandRequest(in StoredCommandRequest) StoredCommandRequest {
	out := in
	out.Argv = append([]string(nil), in.Argv...)
	return out
}
