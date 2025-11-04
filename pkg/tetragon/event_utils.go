package tetragon

import (
	"strings"

	"github.com/cilium/tetragon/api/v1/tetragon"
)

// Extracts the type of the event
func GetEventType(event *tetragon.GetEventsResponse) string {
	switch event.GetEvent().(type) {
	case *tetragon.GetEventsResponse_ProcessExec:
		return "ProcessExec"
	case *tetragon.GetEventsResponse_ProcessExit:
		return "ProcessExit"
	case *tetragon.GetEventsResponse_ProcessKprobe:
		return "ProcessKprobe"
	case *tetragon.GetEventsResponse_ProcessTracepoint:
		return "ProcessTracepoint"
	case *tetragon.GetEventsResponse_ProcessLoader:
		return "ProcessLoader"
	case *tetragon.GetEventsResponse_ProcessUprobe:
		return "ProcessUprobe"
	case *tetragon.GetEventsResponse_ProcessThrottle:
		return "ProcessThrottle"
	default:
		return "Unknown"
	}
}

// Process ID from an event
func GetProcessID(event *tetragon.GetEventsResponse) uint32 {
	switch e := event.GetEvent().(type) {
	case *tetragon.GetEventsResponse_ProcessExec:
		if e.ProcessExec.Process != nil {
			return e.ProcessExec.Process.Pid.Value
		}
	case *tetragon.GetEventsResponse_ProcessExit:
		if e.ProcessExit.Process != nil {
			return e.ProcessExit.Process.Pid.Value
		}
	case *tetragon.GetEventsResponse_ProcessKprobe:
		if e.ProcessKprobe.Process != nil {
			return e.ProcessKprobe.Process.Pid.Value
		}
	case *tetragon.GetEventsResponse_ProcessTracepoint:
		if e.ProcessTracepoint.Process != nil {
			return e.ProcessTracepoint.Process.Pid.Value
		}
	case *tetragon.GetEventsResponse_ProcessLoader:
		if e.ProcessLoader.Process != nil {
			return e.ProcessLoader.Process.Pid.Value
		}
	case *tetragon.GetEventsResponse_ProcessUprobe:
		if e.ProcessUprobe.Process != nil {
			return e.ProcessUprobe.Process.Pid.Value
		}
	}
	return 0
}

// Extract namespace from an event
func GetNamespace(event *tetragon.GetEventsResponse) string {
	switch e := event.GetEvent().(type) {
	case *tetragon.GetEventsResponse_ProcessExec:
		if e.ProcessExec.Process != nil && e.ProcessExec.Process.Pod != nil {
			return e.ProcessExec.Process.Pod.Namespace
		}
	case *tetragon.GetEventsResponse_ProcessExit:
		if e.ProcessExit.Process != nil && e.ProcessExit.Process.Pod != nil {
			return e.ProcessExit.Process.Pod.Namespace
		}
	case *tetragon.GetEventsResponse_ProcessKprobe:
		if e.ProcessKprobe.Process != nil && e.ProcessKprobe.Process.Pod != nil {
			return e.ProcessKprobe.Process.Pod.Namespace
		}
	case *tetragon.GetEventsResponse_ProcessTracepoint:
		if e.ProcessTracepoint.Process != nil && e.ProcessTracepoint.Process.Pod != nil {
			return e.ProcessTracepoint.Process.Pod.Namespace
		}
	case *tetragon.GetEventsResponse_ProcessLoader:
		if e.ProcessLoader.Process != nil && e.ProcessLoader.Process.Pod != nil {
			return e.ProcessLoader.Process.Pod.Namespace
		}
	case *tetragon.GetEventsResponse_ProcessUprobe:
		if e.ProcessUprobe.Process != nil && e.ProcessUprobe.Process.Pod != nil {
			return e.ProcessUprobe.Process.Pod.Namespace
		}
	}
	return ""
}

// Check if an event's command matches the filter
func matchesCommand(event *tetragon.GetEventsResponse, command string) bool {
	var binary string

	switch e := event.GetEvent().(type) {
	case *tetragon.GetEventsResponse_ProcessExec:
		if e.ProcessExec.Process != nil {
			binary = e.ProcessExec.Process.Binary
		}
	case *tetragon.GetEventsResponse_ProcessExit:
		if e.ProcessExit.Process != nil {
			binary = e.ProcessExit.Process.Binary
		}
	case *tetragon.GetEventsResponse_ProcessKprobe:
		if e.ProcessKprobe.Process != nil {
			binary = e.ProcessKprobe.Process.Binary
		}
	case *tetragon.GetEventsResponse_ProcessTracepoint:
		if e.ProcessTracepoint.Process != nil {
			binary = e.ProcessTracepoint.Process.Binary
		}
	case *tetragon.GetEventsResponse_ProcessLoader:
		if e.ProcessLoader.Process != nil {
			binary = e.ProcessLoader.Process.Binary
		}
	case *tetragon.GetEventsResponse_ProcessUprobe:
		if e.ProcessUprobe.Process != nil {
			binary = e.ProcessUprobe.Process.Binary
		}
	}

	return strings.Contains(binary, command)
}

// Maps a Tetragon event to a simplified MCP event format
func ConvertToMCPEvent(event *tetragon.GetEventsResponse, timestamp string) map[string]any {
	if event == nil {
		return map[string]any{
			"type":      "Unknown",
			"timestamp": timestamp,
			"error":     "nil event",
		}
	}

	base := map[string]any{
		"type":      GetEventType(event),
		"timestamp": timestamp,
	}

	switch e := event.GetEvent().(type) {
	case *tetragon.GetEventsResponse_ProcessExec:
		if e.ProcessExec.Process != nil {
			base["process"] = map[string]any{
				"pid":    e.ProcessExec.Process.Pid.Value,
				"binary": e.ProcessExec.Process.Binary,
				"args":   e.ProcessExec.Process.Arguments,
				"flags":  e.ProcessExec.Process.Flags,
			}
			if e.ProcessExec.Process.Pod != nil {
				base["pod"] = map[string]any{
					"namespace": e.ProcessExec.Process.Pod.Namespace,
					"name":      e.ProcessExec.Process.Pod.Name,
				}
			}
			if e.ProcessExec.Parent != nil {
				base["parent"] = map[string]any{
					"pid":    e.ProcessExec.Parent.Pid.Value,
					"binary": e.ProcessExec.Parent.Binary,
				}
			}
		}
	case *tetragon.GetEventsResponse_ProcessExit:
		if e.ProcessExit.Process != nil {
			base["process"] = map[string]any{
				"pid":    e.ProcessExit.Process.Pid.Value,
				"binary": e.ProcessExit.Process.Binary,
			}
			base["exit_code"] = e.ProcessExit.Status
			base["signal"] = e.ProcessExit.Signal
			if e.ProcessExit.Process.Pod != nil {
				base["pod"] = map[string]any{
					"namespace": e.ProcessExit.Process.Pod.Namespace,
					"name":      e.ProcessExit.Process.Pod.Name,
				}
			}
		}
	case *tetragon.GetEventsResponse_ProcessKprobe:
		if e.ProcessKprobe.Process != nil {
			base["process"] = map[string]any{
				"pid":    e.ProcessKprobe.Process.Pid.Value,
				"binary": e.ProcessKprobe.Process.Binary,
			}
			base["function_name"] = e.ProcessKprobe.FunctionName
			base["policy_name"] = e.ProcessKprobe.PolicyName
			if e.ProcessKprobe.Process.Pod != nil {
				base["pod"] = map[string]any{
					"namespace": e.ProcessKprobe.Process.Pod.Namespace,
					"name":      e.ProcessKprobe.Process.Pod.Name,
				}
			}
		}
	case *tetragon.GetEventsResponse_ProcessTracepoint:
		if e.ProcessTracepoint.Process != nil {
			base["process"] = map[string]any{
				"pid":    e.ProcessTracepoint.Process.Pid.Value,
				"binary": e.ProcessTracepoint.Process.Binary,
			}
			base["subsys"] = e.ProcessTracepoint.Subsys
			base["event"] = e.ProcessTracepoint.Event
			base["policy_name"] = e.ProcessTracepoint.PolicyName
			if e.ProcessTracepoint.Process.Pod != nil {
				base["pod"] = map[string]any{
					"namespace": e.ProcessTracepoint.Process.Pod.Namespace,
					"name":      e.ProcessTracepoint.Process.Pod.Name,
				}
			}
		}
	}

	return base
}
