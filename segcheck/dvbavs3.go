package segcheck

import (
	"bytes"
	"fmt"
	"slices"
	"strconv"
	"strings"

	m "github.com/Eyevinn/dash-mpd/mpd"
	"github.com/Eyevinn/mp4ff/mp4"
	"github.com/tobbee/dashcheck/addressing"
	"github.com/tobbee/dashcheck/report"
)

// AVS3 colour and HDR signalling in the MPD checked against the bitstream
// (ETSI TS 103 285 5.4.6 to 5.4.8). The colour description is in the sequence
// display extension, which follows the sequence header in the media samples.
// The av3c box has only the sequence header (T/AI 109.6 5.2.2.1). The code
// points are those of T/AI 109.2 Tables 50 to 52, which differ from CICP: PQ
// is 12 and the BT.2020 non-constant luminance matrix is 8. The colr box is
// not used, since the specifications differ on which of the two it has (CICP
// in ISO/IEC 14496-12 12.1.5.3, T/AI 109.2 in T/AI 109.6 6.2.3).

// avs3Schemes are the namespaces of the AVS3 colour descriptors: that of ETSI
// TS 103 285 Table 3c and that of T/AI 109.6 Table 3, which DVB's own AVS3
// test streams use. Both are accepted.
var avs3Schemes = []string{"urn:avs3:p6:2022:", "urn:avs:avs3:p6:2022:"}

const (
	avs3Primaries = "ColourPrimaries"
	avs3Matrix    = "MatrixCoefficients"
	avs3Transfer  = "TransferCharacteristics"
)

// AVS3 start code values (T/AI 109.2 Table 12).
const (
	avs3SequenceHeader = 0xB0
	avs3IntraPicture   = 0xB3
	avs3Extension      = 0xB5
	avs3InterPicture   = 0xB6
)

var (
	RuleDVBAVS3Colour = report.Register(report.Rule{
		ID: "SEG-DVB-AVS3-COLOUR", Severity: report.Error,
		Desc: "AVS3 ColourPrimaries, MatrixCoefficients and TransferCharacteristics EssentialProperty values must " +
			"match the sequence display extension of the video",
		SpecRef: refDVB + " 5.4.6",
	})
	RuleDVBAVS3HLG10 = report.Register(report.Rule{
		ID: "SEG-DVB-AVS3-HLG10", Severity: report.Warning,
		Desc: "AVS3 HLG10 video should be signalled with the 2017 profile and the AVS3 EssentialProperty ColourPrimaries 9, " +
			"MatrixCoefficients 8 and TransferCharacteristics 14; " +
			"only MPDs for players known to support BT.2020 may leave them out",
		SpecRef: refDVB + " 5.4.7",
	})
	RuleDVBAVS3PQ10 = report.Register(report.Rule{
		ID: "SEG-DVB-AVS3-PQ10", Severity: report.Error,
		Desc: "AVS3 PQ10 video must be signalled with the 2017 profile and the AVS3 EssentialProperty ColourPrimaries 9, " +
			"MatrixCoefficients 8 and TransferCharacteristics 12",
		SpecRef: refDVB + " 5.4.8",
	})
)

// avs3Colour is the colour description of an AVS3 sequence.
type avs3Colour struct {
	described                   bool // false without a sequence display extension or colour_description
	primaries, transfer, matrix int
}

// dvbAVS3MediaRules checks the MPD signalling of AVS3 video against the
// sequences in a media segment (DVB-60 to DVB-64). A sequence can start at
// any random access point, so all of them are checked.
func dvbAVS3MediaRules(rep *addressing.Rep, init *Init, mf *mp4.File, loc report.Location) []report.Finding {
	for _, ms := range mf.Segments {
		for _, frag := range ms.Fragments {
			samples, err := frag.GetFullSamples(init.trex)
			if err != nil {
				continue // reported by CheckMedia
			}
			for _, s := range samples {
				c, ok := avs3SequenceColour(s.Data)
				if !ok {
					continue
				}
				if f := avs3Signalling(rep, c, loc); len(f) > 0 {
					return f
				}
			}
		}
	}
	return nil
}

// avs3SequenceColour reads the colour description from the sequence display
// extension of an AVS3 sample (T/AI 109.2 7.1.2.6). ok is false if the sample
// does not start with a sequence header. The start code emulation prevention
// of T/AI 109.2 annex A does not apply to these structures.
func avs3SequenceColour(sample []byte) (c avs3Colour, ok bool) {
	prefix := []byte{0, 0, 1}
	// Encrypted data can contain any bytes, so the start code must come first.
	if start := bytes.TrimLeft(sample, "\x00"); len(sample)-len(start) < 2 || len(start) < 2 ||
		start[0] != 1 || start[1] != avs3SequenceHeader {
		return c, false
	}
	for {
		i := bytes.Index(sample, prefix)
		if i < 0 || i+3 >= len(sample) {
			return c, true
		}
		code := sample[i+3]
		sample = sample[i+4:]
		switch code {
		case avs3IntraPicture, avs3InterPicture:
			return c, true
		case avs3Extension:
			const displayExtension = 2
			if len(sample) < 5 || sample[0]>>4 != displayExtension {
				continue
			}
			// extension_id, video_format and sample_range fill the first byte,
			// then come colour_description (1 bit) and three 8-bit values.
			v := uint32(sample[1])<<24 | uint32(sample[2])<<16 | uint32(sample[3])<<8 | uint32(sample[4])
			if v>>31 == 1 {
				c = avs3Colour{described: true, primaries: int(v >> 23 & 0xff), transfer: int(v >> 15 & 0xff), matrix: int(v >> 7 & 0xff)}
			}
			return c, true
		}
	}
}

// avs3Signalling compares the descriptors of a Representation with the
// colour description of its video.
func avs3Signalling(rep *addressing.Rep, c avs3Colour, loc report.Location) []report.Finding {
	var f []report.Finding
	// DVB-60 to DVB-62 (upstream compares with the colr box)
	media := map[string]int{avs3Primaries: c.primaries, avs3Matrix: c.matrix, avs3Transfer: c.transfer}
	for _, d := range rep.Essentials {
		name := avs3Property(string(d.SchemeIdUri))
		want, ok := media[name]
		if !ok {
			continue
		}
		switch got, err := strconv.Atoi(d.Value); {
		case err != nil:
			f = append(f, RuleDVBAVS3Colour.New(loc, "EssentialProperty %s has the value %q, not an integer", name, d.Value))
		case !c.described:
			f = append(f, RuleDVBAVS3Colour.New(loc, "EssentialProperty %s is %d, but the video has no colour description", name, got))
		case name == avs3Matrix && got == 8 && want == 9:
			// ETSI TS 101 154 5.16.2.5.1 has the CICP value 9 for the
			// bitstream, where TS 103 285 5.4.7 and 5.4.8 ask for 8 in the MPD.
		case got != want:
			f = append(f, RuleDVBAVS3Colour.New(loc, "EssentialProperty %s is %d, but the sequence display extension has %d", name, got, want))
		}
	}
	if !c.described {
		return f
	}
	// DVB-63, DVB-64 (upstream only reports information). SDR video can also
	// have transfer_characteristics 14 (TS 101 154 5.16.2.5.2), but then with
	// BT.709 primaries.
	switch {
	case c.transfer == 12:
		if missing := missingAVS3Signalling(rep, 12); len(missing) > 0 {
			f = append(f, RuleDVBAVS3PQ10.New(loc, "PQ10 video (transfer_characteristics 12) without %s", strings.Join(missing, ", ")))
		}
	case c.primaries == 9 && c.transfer == 14:
		if missing := missingAVS3Signalling(rep, 14); len(missing) > 0 {
			f = append(f, RuleDVBAVS3HLG10.New(loc, "HLG10 video (colour_primaries 9, transfer_characteristics 14) without %s", strings.Join(missing, ", ")))
		}
	}
	return f
}

// missingAVS3Signalling lists the profile and descriptors of TS 103 285 5.4.7
// and 5.4.8 that the Representation lacks.
func missingAVS3Signalling(rep *addressing.Rep, transfer int) []string {
	var missing []string
	if !rep.HasProfile(profileDVB2017) {
		missing = append(missing, "the profile "+profileDVB2017)
	}
	want := []struct {
		name, value string
	}{{avs3Primaries, "9"}, {avs3Matrix, "8"}, {avs3Transfer, strconv.Itoa(transfer)}}
	for _, w := range want {
		if !slices.ContainsFunc(rep.Essentials, func(d *m.DescriptorType) bool {
			return avs3Property(string(d.SchemeIdUri)) == w.name && d.Value == w.value
		}) {
			missing = append(missing, fmt.Sprintf("EssentialProperty %s%s=%s", avs3Schemes[0], w.name, w.value))
		}
	}
	return missing
}

// avs3Property returns the name of an AVS3 colour descriptor, such as
// ColourPrimaries, or "" for another scheme.
func avs3Property(scheme string) string {
	for _, prefix := range avs3Schemes {
		if name, ok := strings.CutPrefix(scheme, prefix); ok {
			return name
		}
	}
	return ""
}
