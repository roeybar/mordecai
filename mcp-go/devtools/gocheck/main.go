package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func main() {
	os.Exit(command(os.Args[1:]))
}

func command(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "usage: gocheck <rule|gofiles|summarize> [options]")
		return 2
	}
	if args[0] == "summarize" {
		return summaryCommand(args[1:])
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	root := flags.String("root", ".", "module root")
	landed := flags.String("landed", os.Getenv("MCPGO_LANDED"), "landed stages; empty means strict")
	if flags.Parse(args[1:]) != nil || flags.NArg() != 0 {
		return 2
	}
	if args[0] == "gofiles" {
		files, err := GoFiles(*root)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 2
		}
		for _, name := range files {
			fmt.Println(name)
		}
		return 0
	}
	findings, err := Check(args[0], *root, *landed)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	for _, finding := range findings {
		fmt.Println(finding)
	}
	if len(findings) != 0 {
		return 1
	}
	return 0
}

func summaryCommand(args []string) int {
	flags := flag.NewFlagSet("summarize", flag.ContinueOnError)
	var in SummaryInput
	flags.StringVar(&in.Op, "op", "", "operation")
	flags.BoolVar(&in.Race, "race", false, "race enabled")
	flags.IntVar(&in.Memory, "mem", 1152, "cap MiB")
	flags.StringVar(&in.Artifacts, "artifacts", "", "artifact directory")
	flags.IntVar(&in.Exit, "exit", 0, "command exit")
	flags.BoolVar(&in.OOM, "oom", false, "container OOM")
	flags.BoolVar(&in.Tests, "tests", false, "require tests")
	display := flags.String("display-artifacts", "", "artifact path for the host")
	if flags.Parse(args) != nil || in.Op == "" || in.Artifacts == "" || flags.NArg() != 0 {
		return 2
	}
	read := func(name string) string {
		data, err := os.ReadFile(filepath.Join(in.Artifacts, name))
		if err != nil {
			return ""
		}
		return string(data)
	}
	in.Output = read("test.json")
	in.Stderr = read("stderr.log")
	in.Peak = read("mem_peak")
	in.Step = strings.TrimSpace(read("step"))
	artifactDir := in.Artifacts
	if *display != "" {
		in.Artifacts = *display
	}
	summary, err := Summarize(in)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if err := os.WriteFile(filepath.Join(artifactDir, "summary.txt"), []byte(summary.Text), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	fmt.Print(summary.Text)
	return summary.Code
}
