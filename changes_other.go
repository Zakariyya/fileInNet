//go:build !windows

package main

type directoryChanges struct{}

func (*directoryChanges) changed(string) bool { return true }
func (*directoryChanges) close()              {}
