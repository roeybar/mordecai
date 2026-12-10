package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// SummaryInput is an operation's captured output and resource status.
type SummaryInput struct {
	Op        string `json:"op"`
	Race      bool   `json:"race"`
	Memory    int    `json:"memory"`
	Peak      string `json:"peak"`
	Step      string `json:"step"`
	Artifacts string `json:"artifacts"`
	Exit      int    `json:"exit"`
	OOM       bool   `json:"oom"`
	Tests     bool   `json:"tests"`
	Output    string `json:"output"`
	Stderr    string `json:"stderr"`
}

// Summary is bounded terminal output and its classified exit code.
type Summary struct {
	Text   string `json:"text"`
	Result string `json:"result"`
	Code   int    `json:"code"`
}

type event struct {
	Action      string
	Package     string
	Test        string
	Output      string
	FailedBuild string
}

// Summarize classifies an operation and emits at most 4096 ASCII bytes.
func Summarize(in SummaryInput) (Summary, error) {
	packages := map[string]bool{}
	cached := map[string]bool{}
	failed := []string{}
	excerpts := map[string][]string{}
	run, pass, fail, skip := 0, 0, 0, 0
	buildError := in.Exit != 0 && (in.Op == "build" || in.Op == "warm")
	scanner := bufio.NewScanner(strings.NewReader(in.Output))
	scanner.Buffer(make([]byte, 4096), 4*1024*1024)
	for scanner.Scan() {
		var ev event
		if json.Unmarshal(scanner.Bytes(), &ev) != nil {
			continue
		}
		if ev.Package != "" {
			packages[ev.Package] = true
		}
		if ev.FailedBuild != "" {
			buildError = true
		}
		if strings.Contains(ev.Output, "(cached)") {
			cached[ev.Package] = true
		}
		key := ev.Package
		if ev.Test != "" {
			key += "/" + ev.Test
			switch ev.Action {
			case "run":
				run++
			case "pass":
				pass++
			case "fail":
				fail++
			case "skip":
				skip++
			}
		}
		if ev.Output != "" && len(excerpts[key]) < 20 {
			for _, line := range strings.Split(strings.TrimRight(ev.Output, "\n"), "\n") {
				if len(excerpts[key]) < 20 {
					excerpts[key] = append(excerpts[key], line)
				}
			}
		}
		if ev.Action == "fail" && len(failed) < 10 {
			failed = append(failed, key)
		}
	}
	if err := scanner.Err(); err != nil {
		return Summary{}, err
	}
	combined := in.Output + "\n" + in.Stderr
	for _, marker := range []string{"[build failed]", "undefined:", "syntax error:", "build constraints exclude all Go files", "could not import ", "imported and not used", "declared and not used", "cannot use ", "no required module provides package"} {
		if strings.Contains(combined, marker) {
			buildError = true
		}
	}
	result, code := "PASS", 0
	switch {
	case in.OOM || in.Exit != 124 && strings.Contains(combined, "signal: killed"):
		result, code = "OOM", 6
	case in.Exit == 124 || in.Exit == 137 || strings.Contains(combined, "panic: test timed out"):
		result, code = "TIMEOUT", 5
	case in.Exit == 2:
		result, code = "SETUP", 2
	case buildError || in.Exit == 3:
		result, code = "BUILD_ERROR", 3
	case in.Exit != 0 || fail > 0:
		result, code = "FAIL", 1
	case in.Tests && run == 0 && pass == 0 && len(cached) == 0:
		result, code = "NO_TESTS", 4
	}
	peak := "na"
	if bytes, err := strconv.ParseUint(strings.TrimSpace(in.Peak), 10, 64); err == nil {
		peak = fmt.Sprintf("%.1f", float64(bytes)/(1024*1024))
	}
	race := 0
	if in.Race {
		race = 1
	}
	header := fmt.Sprintf("check %s race=%d result=%s mem=%dm mem_peak=%s", in.Op, race, result, in.Memory, peak)
	if in.Step != "" {
		header += " step=" + in.Step
	}
	header += fmt.Sprintf("\npackages run pass fail skip cached\n%d %d %d %d %d %d\n", len(packages), run, pass, fail, skip, len(cached))
	tail := "artifacts: " + in.Artifacts + "/\n"
	header, tail = asciiText(header), asciiText(tail)
	if len(header)+len(tail) > 4096 {
		return Summary{}, fmt.Errorf("summary metadata exceeds 4096 bytes")
	}
	var detail strings.Builder
	appendLine := func(line string) {
		line = asciiText(line) + "\n"
		if len(header)+detail.Len()+len(line)+len(tail) <= 4096 {
			detail.WriteString(line)
		}
	}
	for _, key := range failed {
		appendLine("FAIL " + key)
		for _, line := range excerpts[key] {
			appendLine(line)
		}
	}
	if code != 0 && len(failed) == 0 {
		for i, line := range strings.Split(strings.TrimSpace(in.Stderr), "\n") {
			if i == 20 {
				break
			}
			if line != "" {
				appendLine(line)
			}
		}
	}
	return Summary{Text: header + detail.String() + tail, Result: result, Code: code}, nil
}

func asciiText(value string) string {
	var out strings.Builder
	for _, r := range value {
		if r == '\n' || r == '\t' || r >= 32 && r <= 126 {
			out.WriteRune(r)
		} else {
			fmt.Fprintf(&out, "\\u%04x", r)
		}
	}
	return out.String()
}
