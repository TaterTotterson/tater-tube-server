package taterpak

import (
	"bytes"
	"fmt"
)

type PackProgress struct {
	Phase   string `json:"phase"`
	Done    uint64 `json:"done"`
	Total   uint64 `json:"total"`
	Member  int    `json:"member,omitempty"`
	Members int    `json:"members,omitempty"`
}

type PackReporter func(PackProgress)

func (report PackReporter) Phase(phase string) {
	if report != nil {
		report(PackProgress{Phase: phase})
	}
}

// The worker flushes one progress record at a time. The pipe may split it
// across writes or combine it with output from another command.
type packProgressOutput struct {
	report PackReporter
	line   []byte
}

func (output *packProgressOutput) Write(data []byte) (int, error) {
	n := len(data)
	for len(data) > 0 {
		line, rest, complete := bytes.Cut(data, []byte{'\n'})
		output.line = append(output.line, line[:min(len(line), 160-len(output.line))]...)
		if !complete {
			break
		}
		if frame, found := bytes.CutPrefix(output.line, []byte("TPAK-PROGRESS ")); found {
			var p PackProgress
			if _, err := fmt.Sscanf(string(frame), "%s %d %d %d %d", &p.Phase, &p.Done, &p.Total, &p.Member, &p.Members); err == nil &&
				p.Done <= p.Total && p.Member > 0 && p.Member <= p.Members && p.Members <= 2 {
				switch p.Phase {
				case "preparing", "encoding", "optimizing", "verifying":
					output.report(p)
				}
			}
		}
		output.line = output.line[:0]
		data = rest
	}
	return n, nil
}
