package mpdcheck

import (
	"slices"
	"strings"
	"testing"
)

const llMPD = `<?xml version="1.0" encoding="UTF-8"?>
<MPD xmlns="urn:mpeg:dash:schema:mpd:2011" type="dynamic" availabilityStartTime="1970-01-01T00:00:00Z"
     publishTime="2026-10-18T10:00:00Z" minimumUpdatePeriod="PT2S" timeShiftBufferDepth="PT30S" minBufferTime="PT1S"
     profiles="urn:mpeg:dash:profile:isoff-live:2011,http://www.dashif.org/guidelines/low-latency-live-v5">
  <ServiceDescription id="0">
    <Latency referenceId="0" target="3000" min="2000" max="6000"/>
    <PlaybackRate min="0.96" max="1.04"/>
  </ServiceDescription>
  <Period id="p0" start="PT0S">
    <AdaptationSet id="1" contentType="video" mimeType="video/mp4" codecs="avc1.64001e" segmentAlignment="true">
      <InbandEventStream schemeIdUri="urn:mpeg:dash:event:2012" value="1"/>
      <ProducerReferenceTime id="0" type="encoder" wallClockTime="1970-01-01T00:00:00Z" presentationTime="0">
        <UTCTiming schemeIdUri="urn:mpeg:dash:utc:http-iso:2014" value="https://time.akamai.com/?iso&amp;ms"/>
      </ProducerReferenceTime>
      <Resync type="2" dT="1000000" marker="true"/>
      <SegmentTemplate timescale="1000000" duration="2000000" availabilityTimeOffset="1.5" availabilityTimeComplete="false"
                       media="$RepresentationID$/$Number$.m4s" initialization="$RepresentationID$/init.mp4"/>
      <Representation id="v1" bandwidth="1000000" qualityRanking="2"/>
      <Representation id="v2" bandwidth="2000000" qualityRanking="1"/>
    </AdaptationSet>
  </Period>
  <UTCTiming schemeIdUri="urn:mpeg:dash:utc:http-iso:2014" value="https://time.akamai.com/?iso&amp;ms"/>
  <LeapSecondInformation availabilityStartLeapOffset="37"/>
</MPD>`

// TestEarlyAvailability checks that without the low-latency profile,
// @availabilityTimeOffset alone does not turn on the low-latency rules: it
// makes complete Segments available earlier.
func TestEarlyAvailability(t *testing.T) {
	data := strings.Replace(llMPD, `,http://www.dashif.org/guidelines/low-latency-live-v5`, "", 1)
	data = strings.Replace(data, ` availabilityTimeComplete="false"`, "", 1)
	md, findings := Check([]byte(data), "https://example.com/ll.mpd")
	if md == nil {
		t.Fatalf("MPD not parsed: %v", findings)
	}
	for _, f := range findings {
		if strings.HasPrefix(f.Rule, "MPD-LL-") {
			t.Errorf("unexpected %s: %s", f.Rule, f.Message)
		}
	}
}

func TestLowLatencyMimeType(t *testing.T) {
	cases := []struct {
		mimeType, codecs string
		want             int
	}{
		{"application/mp4", "stpp.ttml.im1t", 0},
		{"application/mp4", "wvtt", 0},
		{"text/mp4", "wvtt", 0},
		{"video/mp4", "stpp.ttml.im1t", 2},
	}
	for _, c := range cases {
		t.Run(c.mimeType+" "+c.codecs, func(t *testing.T) {
			data := strings.Replace(llMPD, `contentType="video" mimeType="video/mp4" codecs="avc1.64001e"`,
				`contentType="text" mimeType="`+c.mimeType+`" codecs="`+c.codecs+`"`, 1)
			_, findings := Check([]byte(data), "https://example.com/ll.mpd")
			got := 0
			for _, f := range findings {
				if f.Rule == "MPD-LL-MIMETYPE" {
					got++
				}
			}
			if got != c.want {
				t.Errorf("%d MPD-LL-MIMETYPE, want %d: %v", got, c.want, findings)
			}
		})
	}
}

func TestLowLatencyRules(t *testing.T) {
	const (
		sd = `<ServiceDescription id="0">
    <Latency referenceId="0" target="3000" min="2000" max="6000"/>
    <PlaybackRate min="0.96" max="1.04"/>
  </ServiceDescription>`
		period       = `<Period id="p0" start="PT0S">`
		sdThenPeriod = sd + "\n  " + period
		rateOnly     = `<PlaybackRate min="0.96" max="1.04"/></ServiceDescription>`
		firstPeriod  = `<Period id="first" start="PT0S" duration="PT10S">`
	)
	cases := []struct {
		name     string
		old, new string
		want     []string
	}{
		{"clean", "", "", nil},
		{"no profile", `,http://www.dashif.org/guidelines/low-latency-live-v5`, "", []string{"MPD-LL-PROFILE"}},
		{"no leap seconds", `<LeapSecondInformation availabilityStartLeapOffset="37"/>`, "", []string{"MPD-LL-LEAPSECOND"}},
		{"no service description", `<Latency referenceId="0" target="3000" min="2000" max="6000"/>`, "", []string{"MPD-LL-SERVICEDESC"}},
		{"no min max", ` min="2000" max="6000"`, "", []string{"MPD-LL-SERVICEDESC-OPTIONAL"}},
		{"service description in the Period", sdThenPeriod, period + sd, nil},
		{"Period description without Latency overrides the MPD's", period, period + `<ServiceDescription id="1">` + rateOnly, []string{"MPD-LL-SERVICEDESC"}},
		{"Period description with another scope", period, period + `<ServiceDescription id="1"><Scope schemeIdUri="urn:example:scope"/>` + rateOnly, nil},
		{"service description in one of two Periods", sdThenPeriod, firstPeriod + sd + `</Period><Period id="p0" start="PT10S">`, []string{"MPD-LL-SERVICEDESC"}},
		{"resync dT above half of the Period's target", period, period + strings.Replace(sd, `target="3000"`, `target="1500"`, 1), []string{"MPD-LL-RESYNC-VALUE"}},
		{"head utc only", `utc:http-iso:2014" value="https://time.akamai.com/?iso&amp;ms"/>
  <Leap`, `utc:http-head:2014" value="https://time.akamai.com/?iso&amp;ms"/>
  <Leap`, []string{"MPD-LL-UTCTIMING"}},
		{"inband value", `value="1"/>`, `value="2"/>`, []string{"MPD-LL-INBAND-VALUE", "MPD-LL-INBAND-VALUE"}},
		{"bad prt type", `type="encoder"`, `type="application"`, []string{"MPD-LL-PRT", "MPD-LL-PRT"}},
		{"same prt id, same reference", `</ProducerReferenceTime>`, `</ProducerReferenceTime>
      <ProducerReferenceTime id="0" wallClockTime="1970-01-01T00:00:00Z" presentationTime="0">
        <UTCTiming schemeIdUri="urn:mpeg:dash:utc:http-iso:2014" value="https://time.akamai.com/?iso&amp;ms"/>
      </ProducerReferenceTime>`, nil},
		{"same prt id, other reference", `</ProducerReferenceTime>`, `</ProducerReferenceTime>
      <ProducerReferenceTime id="0" type="encoder" wallClockTime="1970-01-01T00:00:01Z" presentationTime="0">
        <UTCTiming schemeIdUri="urn:mpeg:dash:utc:http-iso:2014" value="https://time.akamai.com/?iso&amp;ms"/>
      </ProducerReferenceTime>`, []string{"MPD-LL-PRT"}},
		{"chunked without ato", ` availabilityTimeOffset="1.5"`, "", []string{"MPD-LL-CHUNKED", "MPD-LL-CHUNKED"}},
		{"ato without atc", ` availabilityTimeComplete="false"`, "", []string{"MPD-LL-CHUNKED", "MPD-LL-CHUNKED"}},
		{"atc on BaseURL", `<SegmentTemplate timescale="1000000" duration="2000000" availabilityTimeOffset="1.5" availabilityTimeComplete="false"`, `<BaseURL availabilityTimeComplete="false">media/</BaseURL>
      <SegmentTemplate timescale="1000000" duration="2000000" availabilityTimeOffset="1.5"`, nil},
		{"atc true on SegmentTemplate, false on BaseURL", `<SegmentTemplate timescale="1000000" duration="2000000" availabilityTimeOffset="1.5" availabilityTimeComplete="false"`, `<BaseURL availabilityTimeComplete="false">media/</BaseURL>
      <SegmentTemplate timescale="1000000" duration="2000000" availabilityTimeOffset="1.5" availabilityTimeComplete="true"`, []string{"MPD-LL-CHUNKED", "MPD-LL-CHUNKED"}},
		{"no alignment", ` segmentAlignment="true"`, "", []string{"MPD-LL-ALIGNMENT"}},
		{"bad mimeType", `mimeType="video/mp4"`, `mimeType="video/mp2t"`, []string{"MPD-LL-MIMETYPE", "MPD-LL-MIMETYPE"}},
		{"segment mode", ` availabilityTimeOffset="1.5" availabilityTimeComplete="false"`, "", nil},
		{"addressable chunks without k", `media="$RepresentationID$/$Number$.m4s"`, `media="$RepresentationID$/$Number$_$SubNumber$.m4s"`, []string{"MPD-LL-K"}},
		{"addressable chunks with k", `media="$RepresentationID$/$Number$.m4s"`, `k="8" media="$RepresentationID$/$Number$_$SubNumber$.m4s"`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data := llMPD
			if c.old != "" {
				if !strings.Contains(data, c.old) {
					t.Fatalf("test MPD lacks %q", c.old)
				}
				data = strings.Replace(data, c.old, c.new, 1)
			}
			md, findings := Check([]byte(data), "https://example.com/ll.mpd")
			if md == nil {
				t.Fatalf("MPD not parsed: %v", findings)
			}
			var got []string
			for _, f := range findings {
				if strings.HasPrefix(f.Rule, "MPD-LL-") {
					got = append(got, f.Rule)
				}
			}
			slices.Sort(got)
			if !slices.Equal(got, c.want) {
				t.Errorf("got %v, want %v\n%v", got, c.want, findings)
			}
		})
	}
}

// TestResync checks 9.X.4.5 items 4 and 7. The target latency is 3 s, and v1
// is the Representation with the lowest @bandwidth.
func TestResync(t *testing.T) {
	const (
		chunks = `<Resync type="0" dT="500000"/>`
		sap2   = `<Resync type="2" dT="1000000" marker="true"/>`
		short  = `duration="2000000"`
		long   = `duration="4000000"`
		none   = "MPD-LL-RESYNC"
		value  = "MPD-LL-RESYNC-VALUE"
		v1Tag  = `<Representation id="v1" bandwidth="1000000" qualityRanking="2"/>`
		v2Tag  = `<Representation id="v2" bandwidth="2000000" qualityRanking="1"/>`
		rank1  = ` qualityRanking="2"`
		rank2  = ` qualityRanking="1"`
	)
	cases := []struct {
		name         string
		duration     string
		as, v1, v2   string // Resync elements
		rank1, rank2 string
		want         []string
	}{
		{"type 0 on the AdaptationSet", short, chunks, "", "", "", "", nil},
		{"type 0 by default", short, `<Resync dT="500000"/>`, "", "", "", "", nil},
		{"type 0 with marker", short, `<Resync type="0" dT="500000" marker="true"/>`, "", "", "", "", nil},
		{"no Resync", short, "", "", "", rank1, rank2, []string{none, none}},
		{"Resync on one Representation", short, "", sap2, "", rank1, rank2, []string{none}},
		{"long segments, type 0 only", long, chunks, "", "", rank1, rank2, []string{value}},
		{"long segments, no Resync", long, "", "", "", rank1, rank2, []string{none, none, value}},
		{"long segments, type 2 on the lowest", long, chunks, sap2, "", rank1, "", nil},
		{"long segments, type 2 after type 0", long, "", chunks + sap2, chunks, rank1, "", nil},
		{"long segments, type 2 on the AdaptationSet", long, sap2, "", "", rank1, "", nil},
		{"long segments, type 2 on the highest", long, chunks, "", sap2, rank1, rank2, []string{value}},
		{"long segments, type 3 on the lowest", long, chunks, strings.Replace(sap2, `"2"`, `"3"`, 1), "", rank1, rank2, []string{value}},
		{"long segments, no marker", long, chunks, strings.Replace(sap2, ` marker="true"`, "", 1), "", rank1, rank2, []string{value}},
		{"long segments, no dT", long, chunks, `<Resync type="2" marker="true"/>`, "", rank1, rank2, []string{value}},
		{"long segments, dT at the target", long, chunks, strings.Replace(sap2, "1000000", "3000000", 1), "", rank1, "", []string{value}},
		{"long segments, dT above the target", long, chunks, strings.Replace(sap2, "1000000", "3000001", 1), "", rank1, "", []string{value}},
		{"long segments, dT at half the target", long, chunks, strings.Replace(sap2, "1000000", "1500000", 1), "", rank1, "", nil},
		{"long segments, no qualityRanking on the lowest", long, chunks, sap2, "", "", rank2, []string{value}},
		{"segments as long as the target", `duration="3000000"`, chunks, "", "", rank1, rank2, []string{value}},
		{"short SegmentTimeline", "", chunks, "", "", "", "", nil},
	}
	check := func(t *testing.T, data string, want []string) {
		t.Helper()
		md, findings := Check([]byte(data), "https://example.com/ll.mpd")
		if md == nil {
			t.Fatalf("MPD not parsed: %v", findings)
		}
		var got []string
		for _, f := range findings {
			if strings.HasPrefix(f.Rule, "MPD-LL-") || f.Rule == "MPD-XSD" {
				got = append(got, f.Rule)
			}
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("got %v, want %v\n%v", got, want, findings)
		}
	}
	replace := func(t *testing.T, data, old, repl string) string {
		t.Helper()
		if !strings.Contains(data, old) {
			t.Fatalf("test MPD lacks %q", old)
		}
		return strings.Replace(data, old, repl, 1)
	}
	rep := func(id, bandwidth, ranking, resync string) string {
		return `<Representation id="` + id + `" bandwidth="` + bandwidth + `"` + ranking + `>` + resync + `</Representation>`
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			data := replace(t, llMPD, sap2, c.as)
			data = replace(t, data, v1Tag, rep("v1", "1000000", c.rank1, c.v1))
			data = replace(t, data, v2Tag, rep("v2", "2000000", c.rank2, c.v2))
			if c.duration != "" {
				data = replace(t, data, short, c.duration)
			} else {
				data = withTimeline(replace(t, data, " "+short, ""), "2000000")
			}
			check(t, data, c.want)
		})
	}
	t.Run("long SegmentTimeline", func(t *testing.T) {
		data := withTimeline(replace(t, replace(t, llMPD, sap2, chunks), " "+short, ""), "4000000")
		check(t, data, []string{value})
	})
	t.Run("long segments, one Representation", func(t *testing.T) {
		data := replace(t, replace(t, llMPD, sap2, chunks), short, long)
		check(t, replace(t, data, v2Tag, ""), nil)
	})
	t.Run("long segments, no target latency", func(t *testing.T) {
		data := replace(t, replace(t, llMPD, sap2, chunks), short, long)
		check(t, replace(t, data, ` target="3000"`, ""), []string{"MPD-LL-SERVICEDESC"})
	})
}

// withTimeline gives the SegmentTemplate of llMPD, without its @duration, a
// SegmentTimeline whose longest segment has duration d.
func withTimeline(data, d string) string {
	const end = `initialization="$RepresentationID$/init.mp4"/>`
	return strings.Replace(data, end, strings.TrimSuffix(end, "/>")+
		`><SegmentTimeline><S t="0" d="1900000"/><S d="`+d+`" r="-1"/></SegmentTimeline></SegmentTemplate>`, 1)
}
