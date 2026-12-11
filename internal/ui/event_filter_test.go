package ui

import (
	"testing"
	"time"
)

func TestScrollIntervalForFPS(t *testing.T) {
	if got := scrollIntervalForFPS(120); got != time.Second/120 {
		t.Fatalf("scrollIntervalForFPS(120) = %v, want %v", got, time.Second/120)
	}
	if got := scrollIntervalForFPS(60); got != time.Second/60 {
		t.Fatalf("scrollIntervalForFPS(60) = %v, want %v", got, time.Second/60)
	}
	if got := scrollIntervalForFPS(0); got != time.Second/60 {
		t.Fatalf("scrollIntervalForFPS(0) = %v, want %v", got, time.Second/60)
	}
}
