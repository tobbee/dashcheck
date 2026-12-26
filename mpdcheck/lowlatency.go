package mpdcheck

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	m "github.com/Eyevinn/dash-mpd/mpd"
	"github.com/tobbee/dashcheck/addressing"
	"github.com/tobbee/dashcheck/report"
)

// MPD rules ported from the Low Latency module of the DASH-IF Conformance
// tool, which implements the DASH-IF low-latency modes (IOP part 9, "9.X").

const (
	profileLowLatency = "http://www.dashif.org/guidelines/low-latency-live-v5"
	refLL             = "DASH-IF Low-Latency Modes 9.X.4"
)

var (
	RuleLLProfile = report.Register(report.Rule{
		ID: "MPD-LL-PROFILE", Severity: report.Warning,
		Desc: "Low-latency presentations should signal the DASH-IF low-latency profile", SpecRef: refLL + ".1",
	})
	RuleLLInband = report.Register(report.Rule{
		ID: "MPD-LL-INBAND", Severity: report.Warning,
		Desc:    "Low-latency Representations should carry MPD validity expiration events (urn:mpeg:dash:event:2012, @value 1)",
		SpecRef: refLL + ".2",
	})
	RuleLLInbandValue = report.Register(report.Rule{
		ID: "MPD-LL-INBAND-VALUE", Severity: report.Error,
		Desc: "The urn:mpeg:dash:event:2012 InbandEventStream must have @value 1", SpecRef: refLL + ".2",
	})
	RuleLLLeapSecond = report.Register(report.Rule{
		ID: "MPD-LL-LEAPSECOND", Severity: report.Warning,
		Desc: "Low-latency presentations should provide LeapSecondInformation", SpecRef: refLL + ".2",
	})
	RuleLLProducerReferenceTime = report.Register(report.Rule{
		ID: "MPD-LL-PRT", Severity: report.Error,
		Desc:    "Each low-latency AdaptationSet needs a valid ProducerReferenceTime with a unique @id",
		SpecRef: refLL + ".3",
	})
	RuleLLAddressing = report.Register(report.Rule{
		ID: "MPD-LL-ADDRESSING", Severity: report.Error,
		Desc:    "Low-latency AdaptationSets must use a SegmentTemplate with @duration and $Number$, or a SegmentTimeline",
		SpecRef: refLL + ".3",
	})
	RuleLLServiceDescription = report.Register(report.Rule{
		ID: "MPD-LL-SERVICEDESC", Severity: report.Error,
		Desc: "Low-latency presentations need a ServiceDescription with a target Latency", SpecRef: refLL + ".2",
	})
	RuleLLServiceDescriptionOptional = report.Register(report.Rule{
		ID: "MPD-LL-SERVICEDESC-OPTIONAL", Severity: report.Info,
		Desc:    "A low-latency ServiceDescription may give minimum and maximum latency and playback rates",
		SpecRef: refLL + ".2",
	})
	RuleLLUTCTiming = report.Register(report.Rule{
		ID: "MPD-LL-UTCTIMING", Severity: report.Error,
		Desc:    "Low-latency presentations need a UTCTiming with the http-xsdate, http-iso or http-ntp scheme",
		SpecRef: refLL + ".2",
	})
	RuleLLChunked = report.Register(report.Rule{
		ID: "MPD-LL-CHUNKED", Severity: report.Error,
		Desc:    "Chunked low-latency Representations need @availabilityTimeOffset and @availabilityTimeComplete false",
		SpecRef: refLL + ".5",
	})
	RuleLLMode = report.Register(report.Rule{
		ID: "MPD-LL-MODE", Severity: report.Error,
		Desc: "A low-latency AdaptationSet must be either chunked or segment based, not both", SpecRef: refLL + ".3",
	})
	RuleLLAlignment = report.Register(report.Rule{
		ID: "MPD-LL-ALIGNMENT", Severity: report.Error,
		Desc: "Low-latency AdaptationSets must set @segmentAlignment or @subsegmentAlignment", SpecRef: refLL + ".5",
	})
	RuleLLMimeType = report.Register(report.Rule{
		ID: "MPD-LL-MIMETYPE", Severity: report.Error,
		Desc: "Low-latency @mimeType must be the @contentType with /mp4, or application/mp4 for text", SpecRef: refLL + ".5",
	})
	RuleLLResync = report.Register(report.Rule{
		ID: "MPD-LL-RESYNC", Severity: report.Warning,
		Desc:    "Chunked low-latency Representations should have a Resync element, their own or that of the AdaptationSet",
		SpecRef: refLL + ".5",
	})
	RuleLLResyncValue = report.Register(report.Rule{
		ID: "MPD-LL-RESYNC-VALUE", Severity: report.Warning,
		Desc: "AdaptationSets with several chunked Representations should have segments shorter than the target latency, " +
			"or a lowest-bandwidth Representation with @qualityRanking and a Resync with @type 1 or 2, @marker true and " +
			"@dT within the target latency",
		SpecRef: refLL + ".5",
	})
	RuleLLAddressableChunks = report.Register(report.Rule{
		ID: "MPD-LL-K", Severity: report.Error,
		Desc:    "When each chunk is addressable ($SubNumber$), the SegmentTimeline or SegmentTemplate must give @k",
		SpecRef: refLL + ".5, ISO/IEC 23009-1 5.3.9.7",
	})
	RuleLLTimelineRepeat = report.Register(report.Rule{
		ID: "MPD-LL-TIMELINE-REPEAT", Severity: report.Warning,
		Desc:    "Consecutive S elements with the same duration should be combined with @r",
		SpecRef: refLL + ".5",
	})
)

// isLowLatency reports whether a dynamic MPD uses low-latency features: it
// has the low-latency profile or, if chunked is set, Representations with
// @availabilityTimeComplete false. Without the profile, @availabilityTimeOffset
// alone is not low latency: complete Segments are available earlier
// (ISO/IEC 23009-1 5.3.9.5.3).
func isLowLatency(md *m.MPD, reps []*addressing.Rep, chunked bool) bool {
	if md.GetType() != "dynamic" {
		return false
	}
	if profiles(splitProfiles(string(md.Profiles))).has(profileLowLatency) {
		return true
	}
	return chunked && slices.ContainsFunc(reps, func(r *addressing.Rep) bool { return r.ATC != nil && !*r.ATC })
}

// isChunked reports whether a Representation of a low-latency MPD is offered
// in chunks.
func isChunked(r *addressing.Rep) bool {
	return r.ATO > 0 || (r.ATC != nil && !*r.ATC)
}

// llMimeTypeOK reports whether mimeType is "<contentType>/mp4" (ISO/IEC
// 23009-1 8.12.4), optionally with profiles='cmfc'. Text may also be
// application/mp4, the media type of all CMAF text tracks (ISO/IEC 23000-19
// Table 2), which 8.12.4 gives for the subt handler of TTML.
func llMimeTypeOK(mimeType, contentType string) bool {
	types := []string{contentType}
	if contentType == "text" {
		types = append(types, "application")
	}
	for _, t := range types {
		if mimeType == t+"/mp4" || mimeType == t+"/mp4, profiles='cmfc'" {
			return true
		}
	}
	return false
}

// lowLatencyRules checks low-latency MPDs. chunked turns on the rules for
// MPDs with chunked Representations but without the low-latency profile.
func lowLatencyRules(md *m.MPD, chunked bool) []report.Finding {
	reps, _ := addressing.Reps(md, "")
	if !isLowLatency(md, reps, chunked) {
		return nil
	}
	var f []report.Finding
	mpdLoc := report.Location{Path: "MPD"}
	// LL-1
	if !profiles(splitProfiles(string(md.Profiles))).has(profileLowLatency) {
		f = append(f, RuleLLProfile.New(mpdLoc, "low-latency features without the profile %s", profileLowLatency))
	}
	// LL-4
	if md.LeapSecondInformation == nil {
		f = append(f, RuleLLLeapSecond.New(mpdLoc, "no LeapSecondInformation"))
	}
	// LL-10
	f = append(f, checkServiceDescriptions(md, mpdLoc)...)
	// LL-11
	if !slices.ContainsFunc(md.UTCTimings, func(u *m.DescriptorType) bool {
		switch u.SchemeIdUri {
		case "urn:mpeg:dash:utc:http-xsdate:2014", "urn:mpeg:dash:utc:http-iso:2014", "urn:mpeg:dash:utc:http-ntp:2014":
			return true
		}
		return false
	}) {
		f = append(f, RuleLLUTCTiming.New(mpdLoc, "no UTCTiming with http-xsdate, http-iso or http-ntp"))
	}
	prtIDs := map[uint32]prtRef{}
	byAS := map[string][]*addressing.Rep{}
	for _, r := range reps {
		byAS[r.ASPath] = append(byAS[r.ASPath], r)
	}
	for pi, p := range md.Periods {
		for ai, as := range p.AdaptationSets {
			asPath := fmt.Sprintf("Period[%d]/AdaptationSet[%d]", pi, ai)
			loc := report.Location{Path: asPath}
			asReps := byAS[asPath]
			// LL-5, LL-6
			f = append(f, checkProducerReferenceTimes(as, asPath, prtIDs)...)
			// LL-7 to LL-9
			f = append(f, checkLLAddressing(asReps, loc)...)
			// LL-26
			if !as.SegmentAlignment && !as.SubsegmentAlignment {
				f = append(f, RuleLLAlignment.New(loc, "neither @segmentAlignment nor @subsegmentAlignment is true"))
			}
			// LL-37
			nChunked := 0
			for _, r := range asReps {
				if isChunked(r) {
					nChunked++
				}
			}
			if nChunked > 0 && nChunked < len(asReps) {
				f = append(f, RuleLLMode.New(loc, "%d of %d Representations are chunked", nChunked, len(asReps)))
			}
			// LL-29 to LL-33
			f = append(f, checkResync(asReps, loc)...)
			for _, r := range asReps {
				rLoc := r.Loc()
				// LL-20
				if ct := string(as.ContentType); ct != "" && !llMimeTypeOK(r.MimeType, ct) {
					f = append(f, RuleLLMimeType.New(rLoc, "@mimeType %q with @contentType %q", r.MimeType, ct))
				}
				// LL-16, LL-17
				if isChunked(r) {
					if r.ATO <= 0 {
						f = append(f, RuleLLChunked.New(rLoc, "chunked Representation without @availabilityTimeOffset"))
					}
					if r.ATC == nil || *r.ATC {
						f = append(f, RuleLLChunked.New(rLoc, "@availabilityTimeOffset without @availabilityTimeComplete false"))
					}
				}
			}
			for _, rep := range as.Representations {
				f = append(f, checkInbandEvents(as, rep, fmt.Sprintf("%s/Representation[%s]", asPath, rep.Id))...)
			}
			// LL-40
			f = append(f, checkAddressableChunks(p, as, loc)...)
			// LL-39
			for _, t := range []*m.SegmentTemplateType{p.SegmentTemplate, as.SegmentTemplate} {
				if t != nil && t.SegmentTimeline != nil {
					f = append(f, checkTimelineRepeats(t.SegmentTimeline, loc)...)
				}
			}
		}
	}
	return f
}

// checkServiceDescriptions checks the ServiceDescription elements of each
// Period that has its own, and once those of the MPD if other Periods use them.
func checkServiceDescriptions(md *m.MPD, mpdLoc report.Location) []report.Finding {
	var f []report.Finding
	mpdChecked := false
	for pi, p := range md.Periods {
		if len(p.ServiceDescriptions) > 0 {
			loc := report.Location{Path: fmt.Sprintf("Period[%d]", pi)}
			f = append(f, checkServiceDescription(addressing.ServiceDescriptions(md, p), loc)...)
		} else if !mpdChecked {
			mpdChecked = true
			f = append(f, checkServiceDescription(md.ServiceDescription, mpdLoc)...)
		}
	}
	return f
}

func checkServiceDescription(sds []*m.ServiceDescriptionType, loc report.Location) []report.Finding {
	if len(sds) == 0 {
		return []report.Finding{RuleLLServiceDescription.New(loc, "no ServiceDescription")}
	}
	for _, sd := range sds {
		for _, l := range sd.Latencies {
			if l.Target == nil {
				continue
			}
			var f []report.Finding
			if l.Min == nil && l.Max == nil {
				f = append(f, RuleLLServiceDescriptionOptional.New(loc, "Latency without @min and @max"))
			}
			if !slices.ContainsFunc(sd.PlaybackRates, func(pr *m.PlaybackRateType) bool { return pr.Min != 0 && pr.Max != 0 }) {
				f = append(f, RuleLLServiceDescriptionOptional.New(loc, "no PlaybackRate with @min and @max"))
			}
			return f
		}
	}
	return []report.Finding{RuleLLServiceDescription.New(loc, "no ServiceDescription has a Latency with @target")}
}

// prtRef is the first ProducerReferenceTime seen with an @id.
type prtRef struct {
	path, value string
}

// checkProducerReferenceTimes requires a valid ProducerReferenceTime. An @id
// identifies one reference in the whole MPD (9.X.6.2.3), so it may repeat
// only for the same reference, as when each AdaptationSet carries a copy.
// Upstream fails every repeated @id.
func checkProducerReferenceTimes(as *m.AdaptationSetType, asPath string, ids map[uint32]prtRef) []report.Finding {
	var f []report.Finding
	valid := false
	for i, prt := range as.ProducerReferenceTimes {
		path := fmt.Sprintf("%s/ProducerReferenceTime[%d]", asPath, i)
		loc := report.Location{Path: path}
		var problems []string
		if prt.Type != "" && prt.Type != "encoder" && prt.Type != "captured" {
			problems = append(problems, fmt.Sprintf("@type %q", prt.Type))
		}
		if prt.UTCTiming == nil {
			problems = append(problems, "no UTCTiming")
		}
		if prt.WallClockTime == "" {
			problems = append(problems, "no @wallClockTime")
		}
		if len(problems) > 0 {
			f = append(f, RuleLLProducerReferenceTime.New(loc, "invalid ProducerReferenceTime: %s", strings.Join(problems, ", ")))
			continue
		}
		valid = true
		typ := cmp.Or(string(prt.Type), "encoder")
		value := fmt.Sprintf("@type %s, @wallClockTime %s, @presentationTime %d", typ, prt.WallClockTime, prt.PresentationTime)
		if prev, ok := ids[prt.Id]; !ok {
			ids[prt.Id] = prtRef{path, value}
		} else if prev.value != value {
			f = append(f, RuleLLProducerReferenceTime.New(loc, "ProducerReferenceTime@id %d is also used by %s for another reference (%s, not %s)",
				prt.Id, prev.path, prev.value, value))
		}
	}
	if !valid {
		f = append(f, RuleLLProducerReferenceTime.New(report.Location{Path: asPath}, "no valid ProducerReferenceTime"))
	}
	return f
}

func checkLLAddressing(reps []*addressing.Rep, loc report.Location) []report.Finding {
	for _, r := range reps {
		switch r.Kind {
		case addressing.KindNumber, addressing.KindTimelineTime, addressing.KindTimelineNumber:
		default:
			return []report.Finding{RuleLLAddressing.New(loc, "%s addressing", r.Kind)}
		}
	}
	return nil
}

func checkInbandEvents(as *m.AdaptationSetType, rep *m.RepresentationType, path string) []report.Finding {
	var f []report.Finding
	streams := append(slices.Clone(as.InbandEventStreams), rep.InbandEventStreams...)
	found := false
	for _, s := range streams {
		if s.SchemeIdUri != "urn:mpeg:dash:event:2012" {
			continue
		}
		found = true
		if s.Value != "1" {
			f = append(f, RuleLLInbandValue.New(report.Location{Path: path, RepID: rep.Id}, "urn:mpeg:dash:event:2012 @value %q, not 1", s.Value))
		}
	}
	if !found {
		f = append(f, RuleLLInband.New(report.Location{Path: path, RepID: rep.Id}, "no urn:mpeg:dash:event:2012 InbandEventStream"))
	}
	return f
}

// checkResync checks the Resync elements of one AdaptationSet. Each chunked
// Representation should have one, possibly that of the AdaptationSet, of any
// @type: 0 describes chunks without random access (9.X.4.5 item 4, 9.X.6.2.8).
func checkResync(reps []*addressing.Rep, loc report.Location) []report.Finding {
	var f []report.Finding
	var chunked []*addressing.Rep
	for _, r := range reps {
		if !isChunked(r) {
			continue
		}
		chunked = append(chunked, r)
		if len(r.Resyncs) == 0 {
			f = append(f, RuleLLResync.New(r.Loc(), "no Resync element"))
		}
	}
	return append(f, checkDownswitch(chunked, loc)...)
}

// checkDownswitch checks 9.X.4.5 item 7 for the chunked Representations of
// one AdaptationSet. If there are several, a client should be able to switch
// down before its buffer, at most the target latency, runs out: either a) the
// segments are shorter than the target latency, or b) the Representation with
// the lowest @bandwidth has a Resync for random access within the segments.
func checkDownswitch(reps []*addressing.Rep, loc report.Location) []report.Finding {
	if len(reps) < 2 {
		return nil
	}
	target := reps[0].TargetLatency // the same for the whole Period
	var maxDur float64
	lowest := reps[0].Bandwidth
	for _, r := range reps {
		maxDur = max(maxDur, r.MaxSegmentDuration())
		lowest = min(lowest, r.Bandwidth)
	}
	// Without a target latency (MPD-LL-SERVICEDESC) there is nothing to compare with.
	if target == 0 || maxDur < target {
		return nil
	}
	for _, r := range reps {
		if r.Bandwidth != lowest {
			continue
		}
		dT, ok := randomAccessDistance(r)
		if !ok || dT > target {
			continue
		}
		var f []report.Finding
		if dT > target/2 {
			f = append(f, RuleLLResyncValue.New(r.Loc(), "Resync@dT is %.3fs, above half the target latency %.3fs", dT, target))
		}
		if r.QualityRanking == nil {
			f = append(f, RuleLLResyncValue.New(r.Loc(), "no @qualityRanking on the Representation for switching down"))
		}
		return f
	}
	return []report.Finding{RuleLLResyncValue.New(loc, "%.3fs segments are not shorter than the target latency %.3fs, and the lowest "+
		"@bandwidth %d has no Resync with @type 1 or 2, @marker true and @dT within the target latency", maxDur, target, lowest)}
}

// randomAccessDistance returns the shortest @dT in seconds of the Resync
// elements that signal marked random access points of SAP type 1 or 2.
func randomAccessDistance(r *addressing.Rep) (dT float64, ok bool) {
	for _, rs := range r.Resyncs {
		if (rs.Type != 1 && rs.Type != 2) || !rs.Marker || rs.DT == nil || r.Timescale == 0 {
			continue
		}
		if d := float64(*rs.DT) / float64(r.Timescale); !ok || d < dT {
			dT, ok = d, true
		}
	}
	return dT, ok
}

func checkTimelineRepeats(stl *m.SegmentTimelineType, loc report.Location) []report.Finding {
	for i := 1; i < len(stl.S); i++ {
		if stl.S[i].D == stl.S[i-1].D && stl.S[i].T == nil {
			return []report.Finding{RuleLLTimelineRepeat.New(loc, "S[%d] and S[%d] have the same @d and could be one S with @r", i-1, i)}
		}
	}
	return nil
}

// checkAddressableChunks requires @k when a SegmentTemplate addresses each
// chunk with $SubNumber$ (LL-40).
func checkAddressableChunks(p *m.Period, as *m.AdaptationSetType, loc report.Location) []report.Finding {
	tmpls := []*m.SegmentTemplateType{p.SegmentTemplate, as.SegmentTemplate}
	for _, r := range as.Representations {
		tmpls = append(tmpls, r.SegmentTemplate)
	}
	media, hasK := "", false
	for _, t := range tmpls {
		if t == nil {
			continue
		}
		if t.Media != "" {
			media = t.Media
		}
		if t.K != nil {
			hasK = true
		}
		if t.SegmentTimeline != nil && slices.ContainsFunc(t.SegmentTimeline.S, func(s *m.S) bool { return s.K != nil }) {
			hasK = true
		}
	}
	if strings.Contains(media, "$SubNumber$") && !hasK {
		return []report.Finding{RuleLLAddressableChunks.New(loc, "@media %q addresses chunks but no @k is given", media)}
	}
	return nil
}
