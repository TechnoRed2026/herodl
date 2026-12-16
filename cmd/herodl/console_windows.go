package main

import "golang.org/x/sys/windows"

func restoreConsole() func() {
	modes := map[windows.Handle]uint32{}
	for _, h := range []windows.Handle{windows.Stdin, windows.Stdout, windows.Stderr} {
		var mode uint32
		if windows.GetConsoleMode(h, &mode) == nil {
			modes[h] = mode
		}
	}
	return func() {
		for h, mode := range modes {
			_ = windows.SetConsoleMode(h, mode)
		}
	}
}
