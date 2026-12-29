package aum

import (
	"math"
	"testing"
)

func TestBuildTimeOffset(t *testing.T) {
	pan := .5
	strip := func(ms float64) ChannelSpec {
		return ChannelSpec{Kind: KindAudio, Title: "Live", Source: &ChannelSource{Kind: SourceHWInput}, Output: &ChannelOutput{Kind: OutputBus}, Pan: &pan, TimeOffsetMS: ms, AuxSends: []AuxSend{{BusIndex: 1, Amount: .25}}}
	}
	s, _, err := BuildSession(BuildSpec{Channels: []ChannelSpec{strip(-65.35), strip(0)}})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range [][]string{
		{classHWInput, classBusDest, classPan, classTimeOffset, classBusSend},
		{classHWInput, classBusDest, classPan, classBusSend},
	} {
		chain := s.Channels()[i].Nodes
		for j, class := range want {
			if chain[j].ArchiveDescClass != class {
				t.Errorf("strip %d slot %d: %s, want %s", i, j, chain[j].ArchiveDescClass, class)
			}
		}
	}
	if got := s.scalarFloat(nodeStateField(s, s.Channels()[0].Nodes[3], "timeOffset")); got != -65.35 {
		t.Errorf("timeOffset = %g", got)
	}

	midi := ChannelSpec{Kind: KindMIDI, Title: "Brain", TimeOffsetMS: -1}
	for _, ch := range []ChannelSpec{strip(math.NaN()), strip(math.Inf(-1)), midi} {
		if _, _, err := BuildSession(BuildSpec{Channels: []ChannelSpec{ch}}); err == nil {
			t.Errorf("a %s strip took the offset %g", ch.Kind, ch.TimeOffsetMS)
		}
	}
}
