//go:build windows

package main

import "golang.org/x/sys/windows"

// isTTY reports whether fd is a console: a console answers GetConsoleMode; a pipe or a file don't.
func isTTY(fd uintptr) bool {
	var mode uint32
	return windows.GetConsoleMode(windows.Handle(fd), &mode) == nil
}

// ttyWidth is the console fd's width in columns, or 0 when it isn't a console.
func ttyWidth(fd uintptr) int {
	var info windows.ConsoleScreenBufferInfo
	if windows.GetConsoleScreenBufferInfo(windows.Handle(fd), &info) != nil {
		return 0
	}
	return int(info.Window.Right-info.Window.Left) + 1
}

// readHidden reads a line from the console fd without echoing it. Off a console it reads the line as it comes.
func readHidden(fd uintptr) (string, error) {
	var old uint32
	h := windows.Handle(fd)
	if windows.GetConsoleMode(h, &old) != nil {
		return readLine()
	}
	if windows.SetConsoleMode(h, old&^windows.ENABLE_ECHO_INPUT|windows.ENABLE_LINE_INPUT) != nil {
		return readLine()
	}
	defer windows.SetConsoleMode(h, old)
	return readLine()
}
