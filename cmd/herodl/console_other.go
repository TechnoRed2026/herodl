//go:build !windows

package main

func restoreConsole() func() { return func() {} }
