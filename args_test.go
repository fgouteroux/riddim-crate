package main

import (
	"errors"
	"strings"
	"testing"
)

func TestParseArgs(t *testing.T) {
	all := options{source: `E:\My Music`, name: "Warm up", update: true, dryRun: true}
	for _, tc := range []struct {
		args string // separated by |
		want options
	}{
		{`E:\My Music`, options{source: `E:\My Music`}},
		{`-update|-dry-run|-name|Warm up|E:\My Music`, all},
		{`E:\My Music|-update|-dry-run|-name|Warm up`, all},
		{`-update|E:\My Music|--dry-run|--name=Warm up`, all},
		{`E:\My Music"`, options{source: `E:\My Music`}},
		{`-gui`, options{gui: true}},
		{`-gui|E:\M`, options{source: `E:\M`, gui: true}},
		{`-open|-out|D:\test|E:\M`, options{source: `E:\M`, out: `D:\test`, open: true}},
	} {
		got, err := parseArgs(strings.Split(tc.args, "|"))
		if err != nil || got != tc.want {
			t.Errorf("%s: %+v, %v", tc.args, got, err)
		}
	}
}

func TestNoArgumentOpensWindow(t *testing.T) {
	if o, err := parseArgs(nil); err != nil || o != (options{gui: true}) {
		t.Errorf("%+v, %v", o, err)
	}
}

func TestParseArgsHelp(t *testing.T) {
	for _, args := range [][]string{{"-h"}, {"-help"}, {"--help"}, {`E:\M`, "-h"}} {
		if _, err := parseArgs(args); !errors.Is(err, errHelp) {
			t.Errorf("%q: %v", args, err)
		}
	}
}

func TestParseArgsErrors(t *testing.T) {
	for args, want := range map[string]string{
		`-update`:            "folder is missing",
		`E:\M|-updat`:        "unknown option: -updat",
		`E:\M|-name`:         "missing value",
		`E:\My|Music`:        "quotes",
		`E:\My Music" -open`: "remove the",
		`-update=maybe|E:\M`: "invalid option",
	} {
		_, err := parseArgs(strings.Split(args, "|"))
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", args, err, want)
		}
	}
}

// The help must mention every accepted option.
func TestHelpListsEveryOption(t *testing.T) {
	for _, name := range []string{"-name", "-out", "-update", "-dry-run", "-open", "-gui", "-help"} {
		if !strings.Contains(helpText, "  "+name) && !strings.Contains(helpText, ", "+name) {
			t.Errorf("%s missing from the help", name)
		}
	}
}
