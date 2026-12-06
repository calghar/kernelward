// Package testutil provides a fake Tetragon gRPC server and event builders for tests.
package testutil

import (
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/protobuf/types/known/timestamppb"
	"google.golang.org/protobuf/types/known/wrapperspb"
)

// Proc describes the process fields an event builder sets. Zero values are left unset.
type Proc struct {
	ExecID       string
	ParentExecID string
	Namespace    string
	Pod          string
	Container    string // container id from the pod
	Docker       string // container id outside Kubernetes (Process.docker)
	Binary       string
	Args         string
	UID          *uint32 // real uid (process_credentials.uid)
	EUID         *uint32 // effective uid (process_credentials.euid and Process.uid)
	BinaryProps  *tetragon.BinaryProperties
}

// Process builds a Tetragon Process from p with Tetragon v1.8.0 semantics: Process.uid is the effective uid.
func Process(p Proc) *tetragon.Process {
	proc := &tetragon.Process{
		ExecId:           p.ExecID,
		ParentExecId:     p.ParentExecID,
		Binary:           p.Binary,
		Arguments:        p.Args,
		Docker:           p.Docker,
		BinaryProperties: p.BinaryProps,
	}
	if p.UID != nil || p.EUID != nil {
		proc.ProcessCredentials = &tetragon.ProcessCredentials{}
	}
	if p.UID != nil {
		proc.ProcessCredentials.Uid = wrapperspb.UInt32(*p.UID)
	}
	if p.EUID != nil {
		proc.ProcessCredentials.Euid = wrapperspb.UInt32(*p.EUID)
		proc.Uid = wrapperspb.UInt32(*p.EUID)
	}
	if p.Namespace != "" || p.Pod != "" || p.Container != "" {
		proc.Pod = &tetragon.Pod{Namespace: p.Namespace, Name: p.Pod}
		if p.Container != "" {
			proc.Pod.Container = &tetragon.Container{Id: p.Container}
		}
	}
	return proc
}

// Exec builds a process_exec event at t from node.
func Exec(t time.Time, node string, p Proc) *tetragon.GetEventsResponse {
	return &tetragon.GetEventsResponse{
		Event:    &tetragon.GetEventsResponse_ProcessExec{ProcessExec: &tetragon.ProcessExec{Process: Process(p)}},
		NodeName: node,
		Time:     timestamppb.New(t),
	}
}

// Kprobe builds a process_kprobe event at t from node, matched by policy.
func Kprobe(t time.Time, node, policy, function string, p Proc) *tetragon.GetEventsResponse {
	return &tetragon.GetEventsResponse{
		Event: &tetragon.GetEventsResponse_ProcessKprobe{ProcessKprobe: &tetragon.ProcessKprobe{
			Process: Process(p), PolicyName: policy, FunctionName: function,
		}},
		NodeName: node,
		Time:     timestamppb.New(t),
	}
}

// ID returns a pointer to v for the Proc uid fields.
func ID(v uint32) *uint32 { return &v }
