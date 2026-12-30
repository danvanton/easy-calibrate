//go:build !darwin

package main

func detachFromApp() bool { return false }
