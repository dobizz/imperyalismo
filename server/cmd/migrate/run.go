package main

import (
	"context"
	"errors"
	"fmt"
	"io"
)

var errUsage = errors.New("usage: migrate up|down")

type migrator interface {
	Up(ctx context.Context) ([]string, error)
	Down(ctx context.Context) (string, error)
	Close() error
}

func run(ctx context.Context, args []string, out io.Writer, open func() (migrator, error)) (err error) {
	if len(args) != 1 || (args[0] != "up" && args[0] != "down") {
		return errUsage
	}
	m, err := open()
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, m.Close()) }()

	if args[0] == "down" {
		name, err := m.Down(ctx)
		if err != nil {
			return err
		}
		if name == "" {
			return printLine(out, "nothing to roll back")
		}
		return printLine(out, "rolled back "+name)
	}

	applied, err := m.Up(ctx)
	for _, name := range applied {
		err = errors.Join(err, printLine(out, "applied "+name))
	}
	if err == nil && len(applied) == 0 {
		return printLine(out, "already up to date")
	}
	return err
}

func printLine(out io.Writer, line string) error {
	_, err := fmt.Fprintln(out, line)
	return err
}
