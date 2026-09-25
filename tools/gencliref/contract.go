package main

import (
	"fmt"
	"os"
	"sort"
	"strconv"

	"gopkg.in/yaml.v3"
)

// Contract mirrors the frozen CLI command table (contracts/cli/commands.yaml,
// contracts-v0.2). The table is the authority for the CLI reference: the
// generator reads it and never writes it (contracts/README.md freeze rule).
type Contract struct {
	Version     string
	GlobalFlags []GlobalFlag
	ExitCodes   []ExitCode
	Commands    []Command
}

type GlobalFlag struct {
	Name string
	Help string
}

type ExitCode struct {
	Code string
	Text string
}

type Command struct {
	Name      string
	Summary   string
	Example   string
	IO        string
	Bootstrap bool
	Flags     []Flag
}

type Flag struct {
	Field          string
	Kind           string
	Positional     bool
	ListPositional bool
	Help           string
}

type rawContract struct {
	Version     string            `yaml:"version"`
	GlobalFlags []rawGlobalFlag   `yaml:"global_flags"`
	ExitCodes   map[string]string `yaml:"exit_codes"`
	Commands    []rawCommand      `yaml:"commands"`
}

type rawGlobalFlag struct {
	Name string `yaml:"name"`
	Help string `yaml:"help"`
}

type rawCommand struct {
	Name      string    `yaml:"name"`
	Summary   string    `yaml:"summary"`
	Example   string    `yaml:"example"`
	IO        string    `yaml:"io"`
	Bootstrap bool      `yaml:"bootstrap"`
	Flags     []rawFlag `yaml:"flags"`
}

type rawFlag struct {
	Field          string `yaml:"field"`
	Kind           string `yaml:"kind"`
	Positional     bool   `yaml:"positional"`
	ListPositional bool   `yaml:"list_positional"`
	Help           string `yaml:"help"`
}

// ParseContract reads the frozen CLI contract table. Unknown fields are
// ignored so the generator survives additive contract metadata.
func ParseContract(path string) (*Contract, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw rawContract
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	c := &Contract{
		Version:     raw.Version,
		GlobalFlags: make([]GlobalFlag, 0, len(raw.GlobalFlags)),
		Commands:    make([]Command, 0, len(raw.Commands)),
	}
	for _, g := range raw.GlobalFlags {
		c.GlobalFlags = append(c.GlobalFlags, GlobalFlag{Name: g.Name, Help: g.Help})
	}
	// Exit codes render in numeric order regardless of YAML mapping order.
	codes := make([]string, 0, len(raw.ExitCodes))
	for code := range raw.ExitCodes {
		codes = append(codes, code)
	}
	sort.Slice(codes, func(i, j int) bool {
		a, aerr := strconv.Atoi(codes[i])
		b, berr := strconv.Atoi(codes[j])
		if aerr != nil || berr != nil {
			return codes[i] < codes[j]
		}
		return a < b
	})
	for _, code := range codes {
		c.ExitCodes = append(c.ExitCodes, ExitCode{Code: code, Text: raw.ExitCodes[code]})
	}
	for _, cmd := range raw.Commands {
		cc := Command{
			Name:      cmd.Name,
			Summary:   cmd.Summary,
			Example:   cmd.Example,
			IO:        cmd.IO,
			Bootstrap: cmd.Bootstrap,
			Flags:     make([]Flag, 0, len(cmd.Flags)),
		}
		for _, f := range cmd.Flags {
			cc.Flags = append(cc.Flags, Flag{
				Field:          f.Field,
				Kind:           f.Kind,
				Positional:     f.Positional,
				ListPositional: f.ListPositional,
				Help:           f.Help,
			})
		}
		c.Commands = append(c.Commands, cc)
	}
	return c, nil
}
