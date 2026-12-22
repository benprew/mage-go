//go:build !windows

package main

// enableColor reports that the terminal understands color escape sequences.
func enableColor() bool { return true }
