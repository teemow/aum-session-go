package aum

import (
	"reflect"
	"slices"
	"testing"

	"github.com/teemow/midi-device/device"
)

// loopSpec authors a minimal loop-ready layout: a MIDI strip hosting a "brain"
// node (slot 0 of channel 0) and an audio strip hosting a "synth" node (slot 0
// of channel 1) plus a "tap" node (slot 1, same channel — same-channel insert).
func loopSpec() BuildSpec {
	return BuildSpec{
		Title:      "Loop",
		SampleRate: 48000,
		Channels: []ChannelSpec{
			{
				Kind:  KindMIDI,
				Title: "Brain",
				Nodes: []NodeSpec{{
					Component:     device.ProbeComponent{Type: "aumi", Subtype: "Brn1", Manufacturer: "teem"},
					ComponentName: "teemow: ProbeMidiBrain",
					StateDoc:      map[string][]byte{"probeMidiBrainConfig": []byte(`{"host":"box:7800","controlEnabled":true}`)},
				}},
			},
			{
				Kind:  KindAudio,
				Title: "Synth",
				Nodes: []NodeSpec{
					{
						Component:     device.ProbeComponent{Type: "aumu", Subtype: "Syn1", Manufacturer: "test"},
						ComponentName: "Test: Synth",
					},
					{
						Component:     device.ProbeComponent{Type: "aufx", Subtype: "Tap1", Manufacturer: "teem"},
						ComponentName: "teemow: ProbeAudioTap",
						StateDoc:      map[string][]byte{"probeAudioTapConfig": []byte(`{"host":"box:7800","streaming":true,"decimation":4}`)},
					},
				},
			},
			{Kind: KindAudio, Title: "Master"},
		},
		Routes: []MIDIRoute{
			{
				From: MIDIEndpoint{Channel: 0, Slot: 0}, // brain MIDI out
				To: []MIDIEndpoint{
					{Channel: 1, Slot: 0},     // synth MIDI in
					{Builtin: "MIDI Control"}, // AUM transport / control
				},
			},
		},
	}
}

// TestBuildLoopSessionRoundTrips authors the loop layout, encodes, re-opens, and
// asserts the MIDI matrix and the brain's AuStateDoc survived.
func TestBuildLoopSessionRoundTrips(t *testing.T) {
	s, report, err := BuildSession(loopSpec())
	if err != nil {
		t.Fatalf("BuildSession: %v", err)
	}
	if report.Routes != 1 {
		t.Fatalf("report.Routes = %d, want 1", report.Routes)
	}

	data, err := s.Archive().Encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	re, err := Open(data)
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}

	// The matrix must carry the brain's MIDI-out source with two destinations.
	root := re.root
	matrix, ok := re.a.Deref(root["midiMatrixState"]).(map[string]any)
	if !ok {
		t.Fatal("midiMatrixState missing or not a dict after round-trip")
	}
	conns := nsLookup(re, matrix, "connections")
	if conns == nil {
		t.Fatal("connections missing")
	}
	dests := nsLookup(re, conns, "Node:Chan0:Slot0:MIDI OUT")
	arr := re.array(dests)
	if len(arr) != 2 {
		t.Fatalf("brain MIDI OUT has %d destinations, want 2", len(arr))
	}
	got := map[string]bool{}
	for _, d := range arr {
		if str, _ := re.a.Deref(d).(string); str != "" {
			got[str] = true
		}
	}
	if !got["Node:Chan1:Slot0"] || !got["BuiltIn:MIDI Control"] {
		t.Fatalf("destinations = %v, want synth + MIDI Control", got)
	}

	// The brain node's AuStateDoc must carry the config bytes.
	state, ok := re.nodeStateObj(0, 0)
	if !ok {
		t.Fatal("brain node state missing")
	}
	doc := re.rawObj(rawValue(re, state, "AuStateDoc"))
	if doc == nil {
		t.Fatal("AuStateDoc missing on brain node")
	}
	cfg := re.a.Deref(nsLookupRaw(re, doc, "probeMidiBrainConfig"))
	bytes, _ := cfg.([]byte)
	if string(bytes) != `{"host":"box:7800","controlEnabled":true}` {
		t.Fatalf("AuStateDoc config = %q, want the authored JSON", string(bytes))
	}
}

// TestNodeAuStateDoc builds the loop layout, round-trips it, and asserts the
// public getter harvests a node's non-identity fullState (and drops the identity
// keys), the read counterpart of SetAuStateDoc.
func TestNodeAuStateDoc(t *testing.T) {
	s, _, err := BuildSession(loopSpec())
	if err != nil {
		t.Fatalf("BuildSession: %v", err)
	}
	data, err := s.Archive().Encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	re, err := Open(data)
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}

	doc, err := re.NodeAuStateDoc(0, 0) // brain
	if err != nil {
		t.Fatalf("NodeAuStateDoc: %v", err)
	}
	if string(doc["probeMidiBrainConfig"]) != `{"host":"box:7800","controlEnabled":true}` {
		t.Fatalf("brain fullState = %q", string(doc["probeMidiBrainConfig"]))
	}
	for _, k := range []string{"type", "subtype", "manufacturer", "version"} {
		if _, ok := doc[k]; ok {
			t.Errorf("identity key %q should be dropped from NodeAuStateDoc", k)
		}
	}

	// The plain synth node carries identity-only state: empty (non-nil) map.
	syn, err := re.NodeAuStateDoc(1, 0)
	if err != nil {
		t.Fatalf("NodeAuStateDoc synth: %v", err)
	}
	if len(syn) != 0 {
		t.Errorf("identity-only node should yield empty fullState, got %v", syn)
	}

	if _, err := re.NodeAuStateDoc(9, 9); err == nil {
		t.Error("expected error for a missing node")
	}
}

func TestSetAndNodeAuStateValues(t *testing.T) {
	s, _, err := BuildSession(loopSpec())
	if err != nil {
		t.Fatalf("BuildSession: %v", err)
	}
	// Empty synth node has no AuStateDoc -> empty non-nil map.
	empty, err := s.NodeAuStateValues(1, 0)
	if err != nil {
		t.Fatalf("NodeAuStateValues empty: %v", err)
	}
	if empty == nil || len(empty) != 0 {
		t.Fatalf("expected empty non-nil map, got %#v", empty)
	}

	// SetAuStateValues writes typed scalars and round-trips cleanly.
	if err := s.SetAuStateValues(1, 0, map[string]any{
		"BankName":       "Heavy Rock",
		"Drumkit":        "Acoustic",
		"MasterVolume":   0.5,
		"BPM":            120.0,
		"CurrentPattern": 0,
		"HostSync":       false,
		"SongEnabled":    false,
	}); err != nil {
		t.Fatalf("SetAuStateValues: %v", err)
	}
	data, err := s.Archive().Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	re, err := Open(data)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := re.NodeAuStateValues(1, 0)
	if err != nil {
		t.Fatalf("NodeAuStateValues: %v", err)
	}
	if got["BankName"] != "Heavy Rock" || got["Drumkit"] != "Acoustic" || got["MasterVolume"] != 0.5 || got["HostSync"] != false {
		t.Fatalf("unexpected round-tripped StateValues: %#v", got)
	}
	if re.intOr(got["CurrentPattern"], -1) != 0 {
		t.Fatalf("CurrentPattern = %#v, want 0", got["CurrentPattern"])
	}

	if err := s.SetAuStateValues(1, 0, nil); err == nil {
		t.Error("expected error for empty SetAuStateValues")
	}
	if err := s.SetAuStateValues(1, 0, map[string]any{"bad": struct{}{}}); err == nil {
		t.Error("expected error for unsupported value type")
	}
	if err := s.SetAuStateValues(9, 9, map[string]any{"k": "v"}); err == nil {
		t.Error("expected error for missing node")
	}
	if _, err := re.NodeAuStateValues(9, 9); err == nil {
		t.Error("expected error for missing node in NodeAuStateValues")
	}
}

// TestSetAuStateValuesKeepsFloat32BesideDoubles writes a plugin's Float
// settings into a session that already holds a Double 0.0 (as every authored
// session does). Each comes back as the width it was written with: a plugin
// that saved a Float 0 gets a Float, not a Double.
func TestSetAuStateValuesKeepsFloat32BesideDoubles(t *testing.T) {
	s, _, err := BuildSession(loopSpec())
	if err != nil {
		t.Fatalf("BuildSession: %v", err)
	}
	if !slices.Contains(s.Archive().Objects, any(float64(0))) {
		t.Fatal("the session holds no Double 0.0 to be confused with")
	}
	want := map[string]any{"attack": float32(0), "volume": float32(12), "gain": float64(0), "offset": int64(-1)}
	if err := s.SetAuStateValues(1, 0, want); err != nil {
		t.Fatalf("SetAuStateValues: %v", err)
	}
	data, err := s.Archive().Encode()
	if err != nil {
		t.Fatalf("Encode: %v", err)
	}
	re, err := Open(data)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, err := re.NodeAuStateValues(1, 0)
	if err != nil {
		t.Fatalf("NodeAuStateValues: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		for k, v := range want {
			t.Errorf("%s = %T %v, want %T %v", k, got[k], got[k], v, v)
		}
	}
}

// nsLookup resolves an NSDictionary entry by key and dereferences it to a dict.
func nsLookup(s *Session, dict map[string]any, key string) map[string]any {
	return s.rawObj(nsLookupRaw(s, dict, key))
}

// nsLookupRaw returns the raw (possibly UID) value for an NSDictionary key.
func nsLookupRaw(s *Session, dict map[string]any, key string) any {
	keys, _ := dict["NS.keys"].([]any)
	objs, _ := dict["NS.objects"].([]any)
	for i := range keys {
		if i >= len(objs) {
			break
		}
		if ks, _ := s.a.Deref(keys[i]).(string); ks == key {
			return objs[i]
		}
	}
	return nil
}

// matrixFilter returns one field of a destination's filter in the session's
// MIDI matrix.
func matrixFilter(t *testing.T, s *Session, dstKey, field string) int {
	t.Helper()
	matrix := s.dict(s.root["midiMatrixState"])
	filter := s.dict(s.dict(matrix["filters"])[dstKey])
	if filter == nil {
		t.Fatalf("no filter for %s", dstKey)
	}
	return s.intOr(filter[field], -1)
}

// multiTrackSpec authors the layout a multi-track song needs: the real
// ProbeMidiBrain on a MIDI strip and two instruments on their own strips.
func multiTrackSpec(routes []MIDIRoute) BuildSpec {
	synth := func(subtype string) NodeSpec {
		return NodeSpec{
			Component:     device.ProbeComponent{Type: "aumu", Subtype: subtype, Manufacturer: "test"},
			ComponentName: "Test: " + subtype,
		}
	}
	return BuildSpec{
		Channels: []ChannelSpec{
			{Kind: KindMIDI, Title: "Brain", Nodes: []NodeSpec{ProbeBrainNode()}},
			{Kind: KindAudio, Title: "Bass", Nodes: []NodeSpec{synth("Bas1")}},
			{Kind: KindAudio, Title: "Lead", Nodes: []NodeSpec{synth("Led1")}},
			{Kind: KindAudio, Title: "Master"},
		},
		Routes: routes,
	}
}

// TestMIDIRouteSourcePort checks the source key carries the port name AUM
// expects: ProbeMidiBrain's declared output, "MIDI OUT" for an unknown
// component, and an explicit Port verbatim.
func TestMIDIRouteSourcePort(t *testing.T) {
	s, _, err := BuildSession(multiTrackSpec([]MIDIRoute{
		{From: MIDIEndpoint{Channel: 0, Slot: 0}, To: []MIDIEndpoint{{Channel: 1, Slot: 0}}},
		{From: MIDIEndpoint{Channel: 1, Slot: 0}, To: []MIDIEndpoint{{Builtin: "Keyboard"}}},
		{From: MIDIEndpoint{Channel: 2, Slot: 0, Port: "Arp Out"}, To: []MIDIEndpoint{{Channel: 1, Slot: 0}}},
	}))
	if err != nil {
		t.Fatalf("BuildSession: %v", err)
	}
	assertConnection(t, s, "Node:Chan0:Slot0:ProbeMidiBrain", "Node:Chan1:Slot0")
	assertConnection(t, s, "Node:Chan1:Slot0:MIDI OUT", "BuiltIn:Keyboard")
	assertConnection(t, s, "Node:Chan2:Slot0:Arp Out", "Node:Chan1:Slot0")
}

// TestMIDIRouteFilters checks a per-destination channel filter is stored as
// AUM's bitmask (bit n-1 = channel n) and survives a round-trip, while an
// unfiltered destination keeps the pass-through filter.
func TestMIDIRouteFilters(t *testing.T) {
	s, _, err := BuildSession(multiTrackSpec([]MIDIRoute{{
		From: MIDIEndpoint{Channel: 0, Slot: 0},
		To: []MIDIEndpoint{
			{Channel: 1, Slot: 0, Filter: &MIDIFilter{Channels: []int{1}}},
			{Channel: 2, Slot: 0, Filter: &MIDIFilter{Channels: []int{2}, Transpose: -12, StartNote: 36, EndNote: 96}},
			{Builtin: "MIDI Control", Filter: &MIDIFilter{Channels: []int{15, 16}}},
			{Builtin: "Keyboard"},
		},
	}}))
	if err != nil {
		t.Fatalf("BuildSession: %v", err)
	}
	data, err := s.Archive().Encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	re, err := Open(data)
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}

	for _, tc := range []struct {
		dst, field string
		want       int
	}{
		{"Node:Chan1:Slot0", "channelFilter", 1},
		{"Node:Chan1:Slot0", "endNote", 127},
		{"Node:Chan2:Slot0", "channelFilter", 2},
		{"Node:Chan2:Slot0", "transpose", -12},
		{"Node:Chan2:Slot0", "startNote", 36},
		{"Node:Chan2:Slot0", "endNote", 96},
		{"BuiltIn:MIDI Control", "channelFilter", 1<<14 | 1<<15},
		{"BuiltIn:Keyboard", "channelFilter", 0xFFFF},
		{"BuiltIn:Keyboard", "skipByType", 0},
	} {
		if got := matrixFilter(t, re, tc.dst, tc.field); got != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.dst, tc.field, got, tc.want)
		}
	}
}

// TestMIDIRouteFilterErrors checks the two ways a filter can be wrong: values
// outside MIDI's ranges, and two routes disagreeing about one destination.
func TestMIDIRouteFilterErrors(t *testing.T) {
	brain := MIDIEndpoint{Channel: 0, Slot: 0}
	for name, routes := range map[string][]MIDIRoute{
		"channel out of range": {{From: brain, To: []MIDIEndpoint{{Channel: 1, Slot: 0, Filter: &MIDIFilter{Channels: []int{17}}}}}},
		"inverted note range":  {{From: brain, To: []MIDIEndpoint{{Channel: 1, Slot: 0, Filter: &MIDIFilter{StartNote: 80, EndNote: 40}}}}},
		"conflicting filters": {
			{From: brain, To: []MIDIEndpoint{{Channel: 1, Slot: 0, Filter: &MIDIFilter{Channels: []int{1}}}}},
			{From: MIDIEndpoint{Channel: 2, Slot: 0}, To: []MIDIEndpoint{{Channel: 1, Slot: 0, Filter: &MIDIFilter{Channels: []int{2}}}}},
		},
	} {
		if _, _, err := BuildSession(multiTrackSpec(routes)); err == nil {
			t.Errorf("%s: BuildSession succeeded, want an error", name)
		}
	}

	// Two routes may share a destination when they agree on its filter.
	same := &MIDIFilter{Channels: []int{1}}
	if _, _, err := BuildSession(multiTrackSpec([]MIDIRoute{
		{From: brain, To: []MIDIEndpoint{{Channel: 1, Slot: 0, Filter: same}}},
		{From: MIDIEndpoint{Channel: 2, Slot: 0}, To: []MIDIEndpoint{{Channel: 1, Slot: 0, Filter: same}}},
	})); err != nil {
		t.Errorf("agreeing filters: %v", err)
	}
}

// TestMIDIRouteCoreMIDIAndClock checks CoreMIDI sources/destinations and AUM's
// built-in MIDI Clock source round-trip with the exact matrix keys and info
// triples AUM saves (ThreeFoot Bluetooth -> MIDI Control, Clock -> Toro/X-USB).
func TestMIDIRouteCoreMIDIAndClock(t *testing.T) {
	ctl := MIDIEndpoint{Builtin: "MIDI Control", Filter: &MIDIFilter{Channels: []int{1, 15, 16}}}
	spec := multiTrackSpec([]MIDIRoute{
		{From: MIDIEndpoint{Channel: 0, Slot: 0}, To: []MIDIEndpoint{ctl}},
		{From: MIDIEndpoint{CoreMIDI: "ThreeFoot Bluetooth"}, To: []MIDIEndpoint{ctl}},
		{From: MIDIEndpoint{Clock: true}, To: []MIDIEndpoint{
			{CoreMIDI: "Toro"},
			{CoreMIDI: "teemow-pedals Bluetooth"},
		}},
	})
	s, _, err := BuildSession(spec)
	if err != nil {
		t.Fatalf("BuildSession: %v", err)
	}
	data, err := s.Archive().Encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	re, err := Open(data)
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}

	assertConnection(t, re, "CoreMIDISrc:ThreeFoot Bluetooth", "BuiltIn:MIDI Control")
	assertConnection(t, re, "AUM_MIDI_Clock_Src", "CoreMIDIDest:Toro")
	assertConnection(t, re, "AUM_MIDI_Clock_Src", "CoreMIDIDest:teemow-pedals Bluetooth")

	matrix := re.dict(re.root["midiMatrixState"])
	checkInfo := func(dictKey, epKey, wantName, wantCat string) {
		t.Helper()
		info := re.dict(matrix[dictKey])
		arr := re.array(info[epKey])
		if len(arr) != 3 {
			t.Fatalf("%s[%q] len = %d, want 3", dictKey, epKey, len(arr))
		}
		if got := re.str(arr[0]); got != wantName {
			t.Errorf("%s[%q] name = %q, want %q", dictKey, epKey, got, wantName)
		}
		if got := re.str(arr[1]); got != wantCat {
			t.Errorf("%s[%q] category = %q, want %q", dictKey, epKey, got, wantCat)
		}
	}
	checkInfo("sourcesInfo", "CoreMIDISrc:ThreeFoot Bluetooth", "ThreeFoot Bluetooth", "Bluetooth")
	checkInfo("sourcesInfo", "AUM_MIDI_Clock_Src", "MIDI Clock", "Built-in")
	checkInfo("destsInfo", "CoreMIDIDest:Toro", "Toro", "Hardware")
	checkInfo("destsInfo", "CoreMIDIDest:teemow-pedals Bluetooth", "teemow-pedals Bluetooth", "Bluetooth")

	// Reject invalid combinations and Clock as destination.
	for name, routes := range map[string][]MIDIRoute{
		"clock as dest": {{From: MIDIEndpoint{Channel: 0, Slot: 0}, To: []MIDIEndpoint{{Clock: true}}}},
		"mixed kinds":   {{From: MIDIEndpoint{CoreMIDI: "ThreeFoot Bluetooth", Clock: true}, To: []MIDIEndpoint{ctl}}},
	} {
		if _, _, err := BuildSession(multiTrackSpec(routes)); err == nil {
			t.Errorf("%s: BuildSession succeeded, want an error", name)
		}
	}
}

// TestBuildSessionMetronomeAndClock checks configurable metronome routing
// (mono X-USB output 3) and transportClockState fields round-trip cleanly.
func TestBuildSessionMetronomeAndClock(t *testing.T) {
	lvl := 0.75
	spec := BuildSpec{
		Title:    "X32 Click",
		Tempo:    108,
		Hardware: HardwareX32,
		Metronome: &MetronomeSpec{
			HWBusIndex: 1,
			MonoSelect: 1,
		},
		Clock: &ClockSpec{
			BeatsPerBar:      6,
			Metronome:        true,
			MetronomeLevel:   &lvl,
			PreRoll:          1,
			PreRollMetronome: true,
			SendMIDI:         true,
		},
		Channels: []ChannelSpec{{Kind: KindAudio, Title: "Master"}},
	}
	s, _, err := BuildSession(spec)
	if err != nil {
		t.Fatalf("BuildSession: %v", err)
	}
	data, err := s.Archive().Encode()
	if err != nil {
		t.Fatalf("encode: %v", err)
	}
	re, err := Open(data)
	if err != nil {
		t.Fatalf("re-open: %v", err)
	}

	metro, ok := re.Metronome()
	if !ok || metro.HWBusIndex != 1 || metro.MonoSelect != 1 {
		t.Fatalf("Metronome() = (%+v, %v), want ({1 1}, true)", metro, ok)
	}
	clk, ok := re.Clock()
	if !ok {
		t.Fatal("Clock() missing")
	}
	if clk.BeatsPerBar != 6 || !clk.Metronome || clk.PreRoll != 1 || !clk.PreRollMetronome || !clk.SendMIDI {
		t.Fatalf("Clock() = %+v, unexpected fields", clk)
	}
	if clk.MetronomeLevel == nil || *clk.MetronomeLevel < 0.74 || *clk.MetronomeLevel > 0.76 {
		t.Fatalf("MetronomeLevel = %v, want ~0.75", clk.MetronomeLevel)
	}

	// Reject out-of-range metronome and clock settings.
	bad := 1.5
	for name, mut := range map[string]func(*BuildSpec){
		"negative hwBus": func(sp *BuildSpec) { sp.Metronome = &MetronomeSpec{HWBusIndex: -1} },
		"bad monoSelect": func(sp *BuildSpec) { sp.Metronome = &MetronomeSpec{MonoSelect: 3} },
		"bad metroLevel": func(sp *BuildSpec) { sp.Clock = &ClockSpec{MetronomeLevel: &bad} },
		"negative pre":   func(sp *BuildSpec) { sp.Clock = &ClockSpec{PreRoll: -1} },
	} {
		sp := BuildSpec{Channels: []ChannelSpec{{Kind: KindAudio, Title: "Master"}}}
		mut(&sp)
		if _, _, err := BuildSession(sp); err == nil {
			t.Errorf("%s: BuildSession succeeded, want an error", name)
		}
	}
}
