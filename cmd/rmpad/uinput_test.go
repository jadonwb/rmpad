//go:build linux

package main

import (
	"reflect"
	"testing"

	"github.com/jadonwb/rmpad/internal/transform"
)

func TestToolTransitionFilterSplitsSameFramePenToEraser(t *testing.T) {
	var f toolTransitionFilter
	var got []rawEvent
	emit := func(evType, code uint16, value int32) error {
		got = append(got, rawEvent{evType, code, value})
		return nil
	}

	// Frame 1: Pen enters proximity
	_ = f.process(transform.EvKey, btnToolPen, 1, emit)
	_ = f.process(transform.EvSyn, synReport, 0, emit)

	// Frame 2 (Paper Pro Elan pattern): Pen=0 and Rubber=1 in the SAME frame
	_ = f.process(transform.EvKey, btnToolPen, 0, emit)
	_ = f.process(transform.EvKey, btnToolRubber, 1, emit)
	_ = f.process(transform.EvSyn, synReport, 0, emit)

	want := []rawEvent{
		{transform.EvKey, btnToolPen, 1},
		{transform.EvSyn, synReport, 0},
		{transform.EvKey, btnToolPen, 0},
		{transform.EvSyn, synReport, 0}, // injected boundary so libinput sees Eraser!
		{transform.EvKey, btnToolRubber, 1},
		{transform.EvSyn, synReport, 0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestToolTransitionFilterHandlesImplicitSwitch(t *testing.T) {
	var f toolTransitionFilter
	var got []rawEvent
	emit := func(evType, code uint16, value int32) error {
		got = append(got, rawEvent{evType, code, value})
		return nil
	}

	_ = f.process(transform.EvKey, btnToolPen, 1, emit)
	_ = f.process(transform.EvSyn, synReport, 0, emit)
	// Direct Rubber=1 without prior Pen=0
	_ = f.process(transform.EvKey, btnToolRubber, 1, emit)
	_ = f.process(transform.EvSyn, synReport, 0, emit)

	want := []rawEvent{
		{transform.EvKey, btnToolPen, 1},
		{transform.EvSyn, synReport, 0},
		{transform.EvKey, btnToolPen, 0},
		{transform.EvSyn, synReport, 0},
		{transform.EvKey, btnToolRubber, 1},
		{transform.EvSyn, synReport, 0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events mismatch:\ngot:  %+v\nwant: %+v", got, want)
	}
}

func TestToolTransitionFilterPreservesCleanFrames(t *testing.T) {
	var f toolTransitionFilter
	var got []rawEvent
	emit := func(evType, code uint16, value int32) error {
		got = append(got, rawEvent{evType, code, value})
		return nil
	}

	in := []rawEvent{
		{transform.EvKey, btnToolPen, 1},
		{transform.EvSyn, synReport, 0},
		{transform.EvKey, btnToolPen, 0},
		{transform.EvSyn, synReport, 0},
		{transform.EvKey, btnToolRubber, 1},
		{transform.EvSyn, synReport, 0},
	}
	for _, ev := range in {
		_ = f.process(ev.evType, ev.code, ev.value, emit)
	}
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("clean frames should pass through unchanged:\ngot:  %+v\nwant: %+v", got, in)
	}
}
