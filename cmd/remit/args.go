package main

import (
	"fmt"
	"io"
	"os"
	"strings"
)

// usageError is a command line remit can't read. It exits 2.
type usageError struct{ msg string }

func (u usageError) Error() string { return u.msg }

func usagef(format string, args ...any) error {
	return usageError{fmt.Sprintf(format, args...)}
}

// flags maps each flag a command takes to whether it takes a value.
type flags map[string]bool

type parsed struct {
	pos   []string
	flags map[string][]string
	// dash is how many positionals came before --, -1 without one.
	dash int
}

func (p parsed) has(name string) bool { return len(p.flags[name]) > 0 }

// get is the flag's last value, "" when it wasn't given.
func (p parsed) get(name string) string {
	if v := p.flags[name]; len(v) > 0 {
		return v[len(v)-1]
	}
	return ""
}

// message is -m's text, read from stdin for -m -.
func (p parsed) message() (string, error) {
	if !p.has("-m") {
		return "", usagef("the text goes in -m TEXT, or -m - to read it from stdin")
	}
	text := p.get("-m")
	if text == "-" {
		b, err := io.ReadAll(os.Stdin)
		if err != nil {
			return "", err
		}
		text = strings.TrimRight(string(b), "\n")
	}
	if strings.TrimSpace(text) == "" {
		return "", usagef("-m is empty")
	}
	return text, nil
}

// parse splits args into positionals and the flags spec allows, wherever they
// come: td's hooks append the task ID after the flags their command carries.
// Everything after -- is positional.
func parse(args []string, spec flags) (parsed, error) {
	p := parsed{flags: map[string][]string{}, dash: -1}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			p.dash = len(p.pos)
			p.pos = append(p.pos, args[i+1:]...)
			break
		}
		if len(a) < 2 || a[0] != '-' {
			p.pos = append(p.pos, a)
			continue
		}
		name, val, inline := strings.Cut(a, "=")
		if name == "-h" || name == "--help" {
			p.flags["--help"] = append(p.flags["--help"], "")
			continue
		}
		takes, ok := spec[name]
		switch {
		case !ok:
			return p, usagef("unknown flag %s", name)
		case takes && !inline:
			if i+1 == len(args) {
				return p, usagef("%s needs a value", name)
			}
			i++
			val = args[i]
		case !takes && inline:
			return p, usagef("%s takes no value", name)
		}
		p.flags[name] = append(p.flags[name], val)
	}
	return p, nil
}

// shellJoin quotes args for a shell, for a command remit names.
func shellJoin(args []string) string {
	out := make([]string, len(args))
	for i, a := range args {
		if a != "" && strings.Trim(a, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_=./:,@") == "" {
			out[i] = a
		} else {
			out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(out, " ")
}
