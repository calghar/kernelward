package store

import (
	"cmp"
	"regexp"
	"strings"
	"time"

	"github.com/cilium/tetragon/api/v1/tetragon"
	"google.golang.org/protobuf/proto"
)

// NoID marks a uid or euid the event did not carry.
const NoID int64 = -1

// Event is one stored Tetragon event plus the fields queries filter on, extracted once at insert.
// Events are immutable after Add returns.
type Event struct {
	Seq  uint64
	Ref  string // unique among buffered events and never reused by another store; see encodeRef
	Time time.Time
	Node string
	Type string
	Raw  *tetragon.GetEventsResponse

	Cluster      string
	Namespace    string
	Pod          string
	Workload     string
	ContainerID  string
	Binary       string
	Args         string
	ExecID       string
	ParentExecID string
	UID          int64 // real uid from process_credentials
	EUID         int64 // effective uid from process_credentials
	Policy       string
}

// Compare orders events by event time, then by sequence number.
func (e *Event) Compare(o *Event) int {
	return cmp.Or(e.Time.Compare(o.Time), cmp.Compare(e.Seq, o.Seq))
}

// TypeNames returns every event type name the store assigns, in oneof field order.
func TypeNames() []string {
	return []string{
		"exec", "exit", "kprobe", "tracepoint", "loader", "uprobe",
		"throttle", "lsm", "usdt", "test", "rate_limit_info",
	}
}

// TypeName returns the short type name of a Tetragon event, or "" for an unset oneof.
func TypeName(resp *tetragon.GetEventsResponse) string {
	switch resp.GetEvent().(type) {
	case *tetragon.GetEventsResponse_ProcessExec:
		return "exec"
	case *tetragon.GetEventsResponse_ProcessExit:
		return "exit"
	case *tetragon.GetEventsResponse_ProcessKprobe:
		return "kprobe"
	case *tetragon.GetEventsResponse_ProcessTracepoint:
		return "tracepoint"
	case *tetragon.GetEventsResponse_ProcessLoader:
		return "loader"
	case *tetragon.GetEventsResponse_ProcessUprobe:
		return "uprobe"
	case *tetragon.GetEventsResponse_ProcessThrottle:
		return "throttle"
	case *tetragon.GetEventsResponse_ProcessLsm:
		return "lsm"
	case *tetragon.GetEventsResponse_ProcessUsdt:
		return "usdt"
	case *tetragon.GetEventsResponse_Test:
		return "test"
	case *tetragon.GetEventsResponse_RateLimitInfo:
		return "rate_limit_info"
	}
	return ""
}

// Payload returns the message set in the event oneof, e.g. the ProcessKprobe, or nil when it is unset.
func Payload(resp *tetragon.GetEventsResponse) proto.Message {
	m := resp.ProtoReflect()
	fd := m.WhichOneof(m.Descriptor().Oneofs().ByName("event"))
	if fd == nil || fd.Message() == nil {
		return nil
	}
	return m.Get(fd).Message().Interface()
}

// ProcessOf returns the subject process of an event, or nil for types without one.
func ProcessOf(resp *tetragon.GetEventsResponse) *tetragon.Process {
	if p, ok := Payload(resp).(interface{ GetProcess() *tetragon.Process }); ok {
		return p.GetProcess()
	}
	return nil
}

// ParentOf returns the parent process an event carries, or nil.
func ParentOf(resp *tetragon.GetEventsResponse) *tetragon.Process {
	if p, ok := Payload(resp).(interface{ GetParent() *tetragon.Process }); ok {
		return p.GetParent()
	}
	return nil
}

// AncestorsOf returns the ancestor processes an event carries, nearest last as Tetragon sends them.
func AncestorsOf(resp *tetragon.GetEventsResponse) []*tetragon.Process {
	if p, ok := Payload(resp).(interface{ GetAncestors() []*tetragon.Process }); ok {
		return p.GetAncestors()
	}
	return nil
}

func policyOf(resp *tetragon.GetEventsResponse) string {
	if p, ok := Payload(resp).(interface{ GetPolicyName() string }); ok {
		return p.GetPolicyName()
	}
	return ""
}

// newEvent builds an Event with derived fields; source names the node when the event carries none.
func newEvent(resp *tetragon.GetEventsResponse, seq uint64, source, cluster string, received time.Time) *Event {
	ev := &Event{
		Seq:     seq,
		Time:    received,
		Node:    resp.GetNodeName(),
		Type:    TypeName(resp),
		Raw:     resp,
		Cluster: resp.GetClusterName(),
		UID:     NoID,
		EUID:    NoID,
		Policy:  policyOf(resp),
	}
	if ts := resp.GetTime(); ts.IsValid() {
		ev.Time = ts.AsTime()
	}
	if ev.Node == "" {
		ev.Node = source
	}
	if ev.Cluster == "" {
		ev.Cluster = cluster
	}
	if p := ProcessOf(resp); p != nil {
		fillProcess(ev, p)
	}
	return ev
}

func fillProcess(ev *Event, p *tetragon.Process) {
	ev.Binary = p.GetBinary()
	ev.Args = p.GetArguments()
	ev.ExecID = p.GetExecId()
	ev.ParentExecID = p.GetParentExecId()
	pod := p.GetPod()
	ev.Namespace = pod.GetNamespace()
	ev.Pod = pod.GetName()
	ev.ContainerID = pod.GetContainer().GetId()
	if ev.ContainerID == "" {
		ev.ContainerID = p.GetDocker()
	}
	ev.Workload = pod.GetWorkload()
	if ev.Workload == "" {
		ev.Workload = WorkloadOf(ev.Pod)
	}
	// Process.uid is the effective uid in Tetragon v1.8.0; only process_credentials carries the real uid.
	creds := p.GetProcessCredentials()
	if uid := creds.GetUid(); uid != nil {
		ev.UID = int64(uid.GetValue())
	}
	if euid := creds.GetEuid(); euid != nil {
		ev.EUID = int64(euid.GetValue())
	}
}

var (
	podSuffix        = regexp.MustCompile(`-[a-z0-9]{5}$`)
	replicaSetSuffix = regexp.MustCompile(`-[bcdfghjklmnpqrstvwxz2456789]{6,10}$`)
)

// WorkloadOf strips the pod hash and ReplicaSet hash suffixes from a pod name: api-7f9c8d-abcde -> api.
func WorkloadOf(pod string) string {
	trimmed := podSuffix.ReplaceAllString(pod, "")
	if trimmed == pod {
		return pod
	}
	return strings.TrimSuffix(trimmed, replicaSetSuffix.FindString(trimmed))
}
