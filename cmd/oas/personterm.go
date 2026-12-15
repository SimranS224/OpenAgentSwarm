package main

import (
	"errors"
	"fmt"
	"io"
	"strings"
)

// personTerm is the person's own terminal, opened apart from stdin and stdout: oas person shows each change there and
// reads the person's answer there, so neither a pipe on stdin nor a reader of stdout takes part in the decision.
type personTerm interface {
	io.Writer
	// flush discards what was typed before the question was asked, so text typed ahead, or pasted, answers nothing.
	flush() error
	readLine() (string, error)
	Close() error
}

// openPersonTerm opens the controlling terminal: /dev/tty, or the console on Windows. Tests swap it.
var openPersonTerm = openTTY

// personTerminal is the terminal of the person running a person-key command, refused in an agent's session or with
// none. OAS_PERSON=1 doesn't stand in for it: a person key's decisions are read at a terminal or not at all.
func personTerminal(what string) (personTerm, error) {
	if agentSession() {
		return nil, fmt.Errorf("%s is the person's own act, and this runs in an agent's session (OAS_AGENT_SESSION or "+
			"CLAUDECODE is set): run it in your own terminal, on a device that runs no agent", what)
	}
	t, err := openPersonTerm()
	if err != nil {
		return nil, fmt.Errorf("%s is the person's own act, answered at their own terminal, and this process has none "+
			"(%v): run it in your own terminal. OAS_PERSON=1 doesn't stand in for one here", what, err)
	}
	return t, nil
}

// ask puts a question to the person and reads their answer, discarding anything typed before the question.
func ask(t personTerm, question string) (string, error) {
	fmt.Fprint(t, question)
	if err := t.flush(); err != nil {
		return "", fmt.Errorf("can't discard what was typed ahead at the terminal: %w", err)
	}
	s, err := t.readLine()
	if err != nil && s == "" {
		return "", errors.New("the terminal closed before an answer")
	}
	return strings.TrimSpace(s), nil
}
