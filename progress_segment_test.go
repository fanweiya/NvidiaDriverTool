package main

import (
	"math"
	"testing"
)

// TestStepSegmentProgressMapping 验证四段进度与整体进度的换算关系。
func TestStepSegmentProgressMapping(t *testing.T) {
	cases := []struct {
		overall float64
		idx     int
		want    float64
	}{
		{0, 0, 0},
		{0.125, 0, 0.5},
		{0.25, 0, 1},
		{0.25, 1, 0},
		{0.375, 1, 0.5},
		{0.5, 1, 1},
		{0.5, 2, 0},
		{0.625, 2, 0.5},
		{0.75, 2, 1},
		{0.75, 3, 0},
		{0.875, 3, 0.5},
		{1, 3, 1},
		{1, 0, 1},
	}
	for _, c := range cases {
		got := stepSegmentProgress(c.overall, c.idx)
		if math.Abs(got-c.want) > 1e-9 {
			t.Fatalf("stepSegmentProgress(%.3f, %d) = %.6f, want %.6f", c.overall, c.idx, got, c.want)
		}
	}
}

// TestSegmentFillFollowsStepState 验证分段填充由阶段状态决定：
// 已完成阶段恒为满，未开始为空，进行中按整体进度换算。
func TestSegmentFillFollowsStepState(t *testing.T) {
	app := &GUIApp{}
	app.progressValue = 0.375
	app.applyStepState(1, stepActive)

	cases := []struct {
		idx  int
		want float64
	}{
		{0, 1},
		{1, 0.5},
		{2, 0},
		{3, 0},
	}
	for _, c := range cases {
		got := app.segmentFill(c.idx)
		if math.Abs(got-c.want) > 1e-9 {
			t.Fatalf("segmentFill(%d) = %.6f, want %.6f", c.idx, got, c.want)
		}
	}

	app.applyStepState(3, stepDone)
	for i := 0; i < 4; i++ {
		if got := app.segmentFill(i); math.Abs(got-1) > 1e-9 {
			t.Fatalf("segmentFill(%d) after all steps done = %.6f, want 1", i, got)
		}
	}
}
