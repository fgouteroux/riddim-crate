package main

import (
	"errors"
	"strings"
	"testing"

	"riddim-crate/internal/job"
)

func TestParseArgs(t *testing.T) {
	all := job.Options{Source: `E:\My Music`, Name: "Warm up", Update: true, DryRun: true}
	for _, tc := range []struct {
		args string // separated by |
		want job.Options
	}{
		{`E:\My Music`, job.Options{Source: `E:\My Music`}},
		{`-update|-dry-run|-name|Warm up|E:\My Music`, all},
		{`E:\My Music|-update|-dry-run|-name|Warm up`, all},
		{`-update|E:\My Music|--dry-run|--name=Warm up`, all},
		{`E:\My Music"`, job.Options{Source: `E:\My Music`}},
		{`-gui`, job.Options{GUI: true}},
		{`-gui|E:\M`, job.Options{Source: `E:\M`, GUI: true}},
		{`-open|-out|D:\test|E:\M`, job.Options{Source: `E:\M`, Out: `D:\test`, Open: true}},
	} {
		got, err := parseArgs(strings.Split(tc.args, "|"))
		if err != nil || got != tc.want {
			t.Errorf("%s: %+v, %v", tc.args, got, err)
		}
	}
}

func TestNoArgumentOpensWindow(t *testing.T) {
	if o, err := parseArgs(nil); err != nil || o != (job.Options{GUI: true}) {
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

func TestParseArgsVersion(t *testing.T) {
	for _, args := range [][]string{{"-version"}, {"--version"}, {`E:\M`, "-version"}} {
		if _, err := parseArgs(args); !errors.Is(err, errVersion) {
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
	for _, name := range []string{"-name", "-out", "-update", "-dry-run", "-open", "-gui", "-recreate", "-version", "-help",
		"-find", "-folders", "-list", "-list-riddim", "-from", "-set", "-save-set", "-tracks", "-minutes", "-each", "-tempo", "-riddim", "-prefer", "-in", "-lyrics", "-quality", "-without", "-another"} {
		if !strings.Contains(helpText, "  "+name) && !strings.Contains(helpText, ", "+name) {
			t.Errorf("%s missing from the help", name)
		}
	}
}
