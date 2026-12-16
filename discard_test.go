package main

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
