//go:build !windows

package main

// На Unix терминал и так в UTF-8, делать нечего.
func enableUTF8Console() {}
