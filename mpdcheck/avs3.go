package mpdcheck

import (
	"strconv"
	"strings"

	"github.com/tobbee/dashcheck/report"
)

// schemeAVS3Library is the library dependency descriptor of AVS3 video. Its
// syntax is checked with the XML schema (schema/avs3.xsd).
const schemeAVS3Library = "urn:avs:avs3:p6:2022:LibraryDependency"

var RuleAVS3Library = report.Register(report.Rule{
	ID: "MPD-AVS3-LIBRARY", Severity: report.Error,
	Desc: "An AVS3 LibraryDependency with @library_dependency_idc 1 or 3, a stream that depends on library pictures, " +
		"must have a LibraryInfo element",
	SpecRef: "T/AI 109.6 7.4.3, Table 2",
})

// avs3Rules checks the AVS3 library dependency descriptors, whose content the
// MPD model does not keep.
func avs3Rules(raw *rawElem) []report.Finding {
	if raw == nil {
		return nil
	}
	var f []report.Finding
	raw.walk(func(e *rawElem, ancestors []*rawElem) {
		if e.Name != "EssentialProperty" || e.attr("schemeIdUri") != schemeAVS3Library {
			return
		}
		for _, ld := range e.children("LibraryDependency") {
			// MPD-XSD reports a missing or invalid value.
			idc, err := strconv.Atoi(strings.TrimSpace(ld.attr("library_dependency_idc")))
			if err != nil || (idc != 1 && idc != 3) || len(ld.children("LibraryInfo")) > 0 {
				continue
			}
			loc := report.Location{Line: ld.Line, Path: "EssentialProperty/LibraryDependency"}
			for _, a := range ancestors {
				if a.Name == "Representation" {
					loc.RepID = a.attr("id")
				}
			}
			f = append(f, RuleAVS3Library.New(loc, "@library_dependency_idc is %d, but there is no LibraryInfo", idc))
		}
	})
	return f
}
