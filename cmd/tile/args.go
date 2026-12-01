package main

import (
	"strings"
)

// Args holds one command's flags and positional arguments. Flags may come before or after
// positionals, as --name value, --name=value, or a short alias (-m value).
type Args struct {
	Flags      map[string]string
	Positional []string
}

func (a Args) Bool(name string) bool  { return a.Flags[name] == "true" }
func (a Args) Get(name string) string { return a.Flags[name] }
func (a Args) Arg(i int) string {
	if i < len(a.Positional) {
		return a.Positional[i]
	}
	return ""
}

// Spec lists a command's flags: bools take no value; values need one. Aliases map short to long.
type Spec struct {
	Bools   []string
	Values  []string
	Aliases map[string]string
	MaxArgs int
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// parseArgs reads args against spec; --server and --org are accepted everywhere.
func parseArgs(args []string, spec Spec) (Args, error) {
	out := Args{Flags: map[string]string{}}
	values := append([]string{"server", "org"}, spec.Values...)
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			out.Positional = append(out.Positional, args[i+1:]...)
			break
		}
		if !strings.HasPrefix(arg, "-") || arg == "-" {
			out.Positional = append(out.Positional, arg)
			continue
		}
		name, value, hasValue := strings.TrimLeft(arg, "-"), "", false
		if j := strings.Index(name, "="); j >= 0 {
			name, value, hasValue = name[:j], name[j+1:], true
		}
		if long, ok := spec.Aliases[name]; ok {
			name = long
		}
		switch {
		case contains(spec.Bools, name):
			if hasValue {
				return out, fail("--%s doesn't take a value.", name)
			}
			out.Flags[name] = "true"
		case contains(values, name):
			if !hasValue {
				if i+1 >= len(args) {
					return out, fail("--%s needs a value.", name)
				}
				i++
				value = args[i]
			}
			out.Flags[name] = value
		default:
			return out, fail("Unknown option %s. Run `tile help` for usage.", arg)
		}
	}
	if spec.MaxArgs >= 0 && len(out.Positional) > spec.MaxArgs {
		return out, fail("Too many arguments: %s.", strings.Join(out.Positional[spec.MaxArgs:], " "))
	}
	return out, nil
}
