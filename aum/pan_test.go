package aum

import (
	"math"
	"testing"
)

func TestBuildPanAndSendOrder(t *testing.T) {
	pan := -.5
	s, _, err := BuildSession(BuildSpec{Channels: []ChannelSpec{{Kind: KindAudio, Title: "Track", Source: &ChannelSource{Kind: SourceHWInput}, Output: &ChannelOutput{Kind: OutputBus}, Pan: &pan, AuxSends: []AuxSend{{BusIndex: 1, Amount: .25}}, Tap: true}}})
	if err != nil {
		t.Fatal(err)
	}
	chain := s.Channels()[0].Nodes
	want := []string{classHWInput, classBusDest, classPan, classBusSend, classAUXNode}
	for i, cls := range want {
		if chain[i].ArchiveDescClass != cls {
			t.Fatalf("slot %d: %s, want %s", i, chain[i].ArchiveDescClass, cls)
		}
	}
	if got := s.scalarFloat(nodeStateField(s, chain[2], "PanPosition")); got != pan {
		t.Fatalf("pan = %g", got)
	}
	if err := s.SetMapping("Channels/chan0/slot2", "Pan", TypeCC, 22, 14); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPan(0, 2, .75); err != nil {
		t.Fatal(err)
	}
	if got := s.scalarFloat(nodeStateField(s, s.Channels()[0].Nodes[2], "PanPosition")); got != .75 {
		t.Fatalf("edited pan = %g", got)
	}
}

// A Bus Send's amount is a target of its slot, as AUM catalogues it, so a CC
// can move the send while the session plays.
func TestBuildSendAmountTarget(t *testing.T) {
	s, _, err := BuildSession(BuildSpec{Channels: []ChannelSpec{{Kind: KindAudio, Title: "Track", Source: &ChannelSource{Kind: SourceHWInput}, Output: &ChannelOutput{Kind: OutputBus}, AuxSends: []AuxSend{{BusIndex: 1, Amount: .25}, {BusIndex: 2, Amount: .5}}}}})
	if err != nil {
		t.Fatal(err)
	}
	for _, slot := range []string{"slot2", "slot3"} {
		m, ok := s.FindMapping("Channels/chan0/"+slot, SendAmountTarget)
		if !ok {
			t.Fatalf("%s has no %q placeholder", slot, SendAmountTarget)
		}
		if m.Spec.Enabled {
			t.Fatalf("%s's %q is mapped before anyone mapped it", slot, SendAmountTarget)
		}
	}
	if err := s.SetMapping("Channels/chan0/slot3", SendAmountTarget, TypeCC, 30, 13); err != nil {
		t.Fatal(err)
	}
	m, _ := s.FindMapping("Channels/chan0/slot3", SendAmountTarget)
	if !m.Spec.Enabled || m.Spec.Data1 != 30 || m.Spec.Channel != 13 {
		t.Fatalf("mapped send amount = %+v", m.Spec)
	}
	// Other built-ins keep their own targets alone: the output has none.
	if _, ok := s.FindMapping("Channels/chan0/slot1", SendAmountTarget); ok {
		t.Fatalf("the bus destination lists %q", SendAmountTarget)
	}
}

func TestBuildPanValidation(t *testing.T) {
	for _, v := range []float64{-1.01, 1.01, math.NaN(), math.Inf(1)} {
		if _, _, err := BuildSession(BuildSpec{Channels: []ChannelSpec{{Kind: KindAudio, Pan: &v}}}); err == nil {
			t.Fatalf("accepted pan %g", v)
		}
	}
	v := 0.0
	if _, _, err := BuildSession(BuildSpec{Channels: []ChannelSpec{{Kind: KindMIDI, Pan: &v}}}); err == nil {
		t.Fatal("MIDI strip accepted a panner")
	}
}
