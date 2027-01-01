package segcheck

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	m "github.com/Eyevinn/dash-mpd/mpd"
	"github.com/Eyevinn/mp4ff/mp4"
	"github.com/tobbee/dashcheck/addressing"
	"github.com/tobbee/dashcheck/report"
)

// avs3SeqHeader is the start of an AVS3 sequence header: High 10-bit
// profile (0x32), level 8.0.60 (0x54).
var avs3SeqHeader = []byte{0, 0, 1, 0xB0, 0x32, 0x54, 0x89, 0xE0, 0x12, 0x1C}

// avs3DisplayExt is a sequence display extension with a colour description.
func avs3DisplayExt(primaries, transfer, matrix byte) []byte {
	v := uint32(1)<<31 | uint32(primaries)<<23 | uint32(transfer)<<15 | uint32(matrix)<<7
	return []byte{0, 0, 1, 0xB5, 0x20, byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v), 0x3C, 0x04, 0x38, 0x80}
}

func avs3Sample(parts ...[]byte) []byte {
	intraPicture := []byte{0, 0, 1, 0xB3, 0x12, 0x34, 0, 0, 1, 0x00, 0x56}
	return append(bytes.Join(parts, nil), intraPicture...)
}

func TestAVS3SequenceColour(t *testing.T) {
	otherExt := []byte{0, 0, 1, 0xB5, 0xA0, 0x12, 0x34, 0x56, 0x78} // mastering display
	userData := []byte{0, 0, 1, 0xB2, 0x20, 0x84, 0x86, 0x04, 0x80}
	hdr := avs3DisplayExt(9, 12, 8)
	pq := avs3Colour{described: true, primaries: 9, transfer: 12, matrix: 8}
	cases := []struct {
		desc   string
		sample []byte
		want   avs3Colour
		wantOK bool
	}{
		{"display extension", avs3Sample(avs3SeqHeader, hdr), pq, true},
		{"four-byte prefix", avs3Sample([]byte{0}, avs3SeqHeader, hdr), pq, true},
		{"after user data and another extension", avs3Sample(avs3SeqHeader, userData, otherExt, hdr), pq, true},
		{"all bits of the values", avs3Sample(avs3SeqHeader, avs3DisplayExt(255, 1, 254)), avs3Colour{true, 255, 1, 254}, true},
		{"no display extension", avs3Sample(avs3SeqHeader), avs3Colour{}, true},
		{"no colour description", avs3Sample(avs3SeqHeader, []byte{0, 0, 1, 0xB5, 0x20, 0x1E, 0x02, 0x1C, 0x40}), avs3Colour{}, true},
		{"extension after the picture header", append(avs3Sample(avs3SeqHeader), hdr...), avs3Colour{}, true},
		{"truncated extension", append(slices.Clone(avs3SeqHeader), hdr[:7]...), avs3Colour{}, true},
		{"no sequence header", avs3Sample(), avs3Colour{}, false},
		{"start code inside encrypted data", append([]byte{0x5A}, avs3Sample(avs3SeqHeader, hdr)...), avs3Colour{}, false},
		{"empty", nil, avs3Colour{}, false},
		{"only zeros", []byte{0, 0, 0, 0}, avs3Colour{}, false},
	}
	for _, c := range cases {
		if got, ok := avs3SequenceColour(c.sample); got != c.want || ok != c.wantOK {
			t.Errorf("%s: got %+v %v, want %+v %v", c.desc, got, ok, c.want, c.wantOK)
		}
	}
}

func avs3Descriptors(prefix, primaries, matrix, transfer string) []*m.DescriptorType {
	var ds []*m.DescriptorType
	for _, d := range [][2]string{{avs3Primaries, primaries}, {avs3Matrix, matrix}, {avs3Transfer, transfer}} {
		if d[1] != "" {
			ds = append(ds, &m.DescriptorType{SchemeIdUri: m.AnyURI(prefix + d[0]), Value: d[1]})
		}
	}
	return ds
}

func TestDVBAVS3Signalling(t *testing.T) {
	_, video := dvbReps(t)
	video.Profiles = []string{profileDVB2017}
	sdr := avs3Colour{described: true, primaries: 1, transfer: 1, matrix: 1}
	pq := avs3Colour{described: true, primaries: 9, transfer: 12, matrix: 8}
	hlg := avs3Colour{described: true, primaries: 9, transfer: 14, matrix: 8}
	with := func(c avs3Colour, matrix int) avs3Colour { c.matrix = matrix; return c }
	dvb := func(primaries, matrix, transfer string) []*m.DescriptorType {
		return avs3Descriptors(avs3Schemes[0], primaries, matrix, transfer)
	}
	avs := func(primaries, matrix, transfer string) []*m.DescriptorType {
		return avs3Descriptors(avs3Schemes[1], primaries, matrix, transfer)
	}
	const colour, pq10, hlg10 = "SEG-DVB-AVS3-COLOUR", "SEG-DVB-AVS3-PQ10", "SEG-DVB-AVS3-HLG10"
	cases := []struct {
		desc       string
		colour     avs3Colour
		essentials []*m.DescriptorType
		profile    string
		want       []string
	}{
		{"SDR without descriptors", sdr, nil, "", nil},
		{"SDR signalled", sdr, dvb("1", "1", "1"), "", nil},
		{"SDR with transfer 14", avs3Colour{true, 1, 14, 1}, nil, "", nil},
		{"primaries differ", sdr, dvb("9", "", ""), "", []string{colour}},
		{"matrix differs", sdr, dvb("", "8", ""), "", []string{colour}},
		{"transfer differs", sdr, dvb("", "", "14"), "", []string{colour}},
		{"all differ", sdr, dvb("9", "8", "14"), "", []string{colour, colour, colour}},
		{"differs with the AVS scheme", sdr, avs("9", "", ""), "", []string{colour}},
		{"AVS LibraryDependency", sdr, []*m.DescriptorType{{SchemeIdUri: "urn:avs:avs3:p6:2022:LibraryDependency"}}, "", nil},
		{"not an integer", sdr, dvb("BT.709", "", ""), "", []string{colour}},
		{"no colour description", avs3Colour{}, dvb("1", "", ""), "", []string{colour}},
		{"no colour description or descriptors", avs3Colour{}, nil, "", nil},
		{"CICP scheme", sdr, []*m.DescriptorType{{SchemeIdUri: schemeColourPrimaries, Value: "9"}}, "", nil},
		{"PQ10 signalled", pq, dvb("9", "8", "12"), "", nil},
		{"PQ10 with matrix 9 in the media", with(pq, 9), dvb("9", "8", "12"), "", nil},
		{"PQ10 with matrix 9 in the MPD", pq, dvb("9", "9", "12"), "", []string{colour, pq10}},
		{"PQ10 with matrix 9 in both", with(pq, 9), dvb("9", "9", "12"), "", []string{pq10}},
		{"PQ10 with the CICP transfer value", pq, dvb("9", "8", "16"), "", []string{colour, pq10}},
		{"PQ10 without descriptors", pq, nil, "", []string{pq10}},
		{"PQ10 with the 2014 profile", pq, dvb("9", "8", "12"), profileDVB2014, []string{pq10}},
		{"PQ10 with the AVS scheme", pq, avs("9", "8", "12"), "", nil},
		{"PQ10 with the AVS scheme without transfer", pq, avs("9", "8", ""), "", []string{pq10}},
		{"HLG10 signalled", hlg, dvb("9", "8", "14"), "", nil},
		{"HLG10 with the AVS scheme", hlg, avs("9", "8", "14"), "", nil},
		{"HLG10 without matrix", hlg, dvb("9", "", "14"), "", []string{hlg10}},
		{"HLG10 without descriptors", hlg, nil, "", []string{hlg10}},
	}
	for _, c := range cases {
		r := video
		r.Essentials = c.essentials
		if c.profile != "" {
			r.Profiles = []string{c.profile}
		}
		f := avs3Signalling(&r, c.colour, r.Loc())
		if got := ruleIDs(f); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.desc, f, c.want)
		}
	}
}

// avs3Track makes an initialization segment and a media segment with the samples.
func avs3Track(t *testing.T, samples ...[]byte) (initSeg, media []byte) {
	t.Helper()
	init := mp4.CreateEmptyInit()
	trak := init.AddEmptyTrack(90000, "video", "und")
	av3c := &mp4.Av3cBox{Avs3Config: mp4.Avs3DecoderConfigurationRecord{ConfigurationVersion: 1,
		SequenceHeaderLength: uint16(len(avs3SeqHeader)), SequenceHeader: avs3SeqHeader}}
	trak.Mdia.Minf.Stbl.Stsd.AddChild(mp4.CreateVisualSampleEntryBox("avs3", 640, 360, av3c))
	frag, err := mp4.CreateFragment(1, trak.Tkhd.TrackID)
	if err != nil {
		t.Fatal(err)
	}
	for i, s := range samples {
		frag.AddFullSample(mp4.FullSample{Sample: mp4.NewSample(mp4.SyncSampleFlags, 90000, uint32(len(s)), 0),
			DecodeTime: uint64(i) * 90000, Data: s})
	}
	seg := mp4.NewMediaSegment()
	seg.AddFragment(frag)
	var ib, mb bytes.Buffer
	if err := init.Encode(&ib); err != nil {
		t.Fatal(err)
	}
	if err := seg.Encode(&mb); err != nil {
		t.Fatal(err)
	}
	return ib.Bytes(), mb.Bytes()
}

// TestDVBAVS3Segments checks that the rules see the samples of real segments.
func TestDVBAVS3Segments(t *testing.T) {
	_, video := dvbReps(t)
	video.Codecs = "avs3.32.54"
	sdr := avs3Sample(avs3SeqHeader, avs3DisplayExt(1, 1, 1))
	pq := avs3Sample(avs3SeqHeader, avs3DisplayExt(9, 12, 8))
	inter := []byte{0, 0, 1, 0xB6, 0x12, 0x34}
	cases := []struct {
		desc       string
		samples    [][]byte
		profiles   []string
		essentials []*m.DescriptorType
		want       []string
	}{
		{"SDR", [][]byte{sdr, inter}, []string{profileDVB2017}, nil, nil},
		{"PQ10 signalled", [][]byte{pq, inter}, []string{profileDVB2017}, avs3Descriptors(avs3Schemes[0], "9", "8", "12"), nil},
		{"PQ10 not signalled", [][]byte{pq, inter, pq}, []string{profileDVB2017}, nil, []string{"SEG-DVB-AVS3-PQ10"}},
		{"PQ10 from the third sample", [][]byte{sdr, inter, pq}, []string{profileDVB2017}, nil, []string{"SEG-DVB-AVS3-PQ10"}},
		{"not DVB", [][]byte{pq, inter}, []string{"urn:mpeg:dash:profile:isoff-live:2011"}, nil, nil},
	}
	for _, c := range cases {
		r := video
		r.Profiles, r.Essentials = c.profiles, c.essentials
		initSeg, media := avs3Track(t, c.samples...)
		init, _ := CheckInit(initSeg, &r, r.Loc())
		if init == nil || init.SampleEntry != "avs3" {
			t.Fatalf("%s: init %+v", c.desc, init)
		}
		_, f := CheckMedia(media, init, &r, addressing.Segment{}, false)
		f = slices.DeleteFunc(f, func(x report.Finding) bool { return !strings.HasPrefix(x.Rule, "SEG-DVB-AVS3-") })
		if got := ruleIDs(f); !slices.Equal(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.desc, f, c.want)
		}
	}
}
