package mpdcheck

import (
	"slices"
	"strings"
	"testing"
)

// avs3MPD has an AVS3 Representation that depends on the library pictures of another one.
const avs3MPD = `<?xml version="1.0" encoding="UTF-8"?>
<MPD xmlns="urn:mpeg:dash:schema:mpd:2011" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance"
     xmlns:avs3="urn:avs:avs3:p6:2022" type="static" mediaPresentationDuration="PT8S"
     profiles="urn:mpeg:dash:profile:isoff-live:2011" minBufferTime="PT2S">
  <Period id="p0">
    <AdaptationSet id="1" contentType="video" mimeType="video/mp4" codecs="avs3.32.54">
      <SegmentTemplate duration="2" media="$RepresentationID$/$Number$.m4s" initialization="$RepresentationID$/init.mp4"/>
      <Representation id="seq" bandwidth="1000000" width="1920" height="1080" associationId="lib" associationType="a3lr">
        <EssentialProperty schemeIdUri="urn:avs:avs3:p6:2022:LibraryDependency">
          <avs3:LibraryDependency xsi:type="avs3:LibraryDependencyType" library_dependency_idc="1">
            <avs3:LibraryInfo library_pid="0" segmentURL="lib/1.m4s"/>
          </avs3:LibraryDependency>
        </EssentialProperty>
      </Representation>
      <Representation id="lib" bandwidth="100000" width="1920" height="1080">
        <EssentialProperty schemeIdUri="urn:avs:avs3:p6:2022:LibraryDependency">
          <avs3:LibraryDependency xsi:type="avs3:LibraryDependencyType" library_dependency_idc="2"/>
        </EssentialProperty>
      </Representation>
    </AdaptationSet>
  </Period>
</MPD>`

func TestAVS3Rules(t *testing.T) {
	const (
		info = `<avs3:LibraryInfo library_pid="0" segmentURL="lib/1.m4s"/>`
		idc1 = `library_dependency_idc="1"`
	)
	cases := []struct {
		name string
		repl []string // old and new strings
		want []string
	}{
		{"clean", nil, nil},
		{"dependent without LibraryInfo", []string{info, ""}, []string{"MPD-AVS3-LIBRARY"}},
		{"dependent with a library, without LibraryInfo", []string{info, "", idc1, `library_dependency_idc="3"`}, []string{"MPD-AVS3-LIBRARY"}},
		{"dependent with a library", []string{idc1, `library_dependency_idc="3"`}, nil},
		{"two LibraryInfo", []string{info, info + info}, nil},
		{"independent without LibraryInfo", []string{info, "", idc1, `library_dependency_idc="0"`}, nil},
		{"value with whitespace", []string{info, "", idc1, `library_dependency_idc=" 1 "`}, []string{"MPD-AVS3-LIBRARY"}},
		{"no value", []string{info, "", idc1, ""}, []string{"MPD-XSD"}},
		{"another scheme", []string{info, "", `"urn:avs:avs3:p6:2022:LibraryDependency"`, `"urn:example"`}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for i := 0; i < len(c.repl); i += 2 {
				if !strings.Contains(avs3MPD, c.repl[i]) {
					t.Fatalf("test MPD lacks %q", c.repl[i])
				}
			}
			_, findings := Check([]byte(strings.NewReplacer(c.repl...).Replace(avs3MPD)), "https://example.com/avs3.mpd")
			var got []string
			for _, f := range findings {
				got = append(got, f.Rule)
				if f.Rule == "MPD-AVS3-LIBRARY" && (f.Location.RepID != "seq" || f.Location.Line != 10) {
					t.Errorf("location %+v, want Representation seq on line 10", f.Location)
				}
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v\n%v", got, c.want, findings)
			}
		})
	}
}
