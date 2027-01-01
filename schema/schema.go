// Package schema validates MPDs against the MPEG-DASH XML schema.
//
// The schema files in xsd/ are the 6th edition DASH-MPD.xsd from
// github.com/MPEGGroup/DASHSchema with its internal DTD entities expanded
// (xmllint --noent --dropdtd), since the validator does not support DTDs,
// plus the W3C xlink.xsd and xml.xsd that it imports. ContentSteering@
// defaultServiceLocation is a list there, as the text of the 6th edition
// says, instead of a single token (see MPEGGroup/DASHSchema#171). The
// subdirectories hold older editions from the branches 2nd-Ed+AMD1 and
// 4th-AMD1, which other specifications reference.
//
// avs3.xsd declares the AVS3 library dependency descriptor for all editions.
// The DASH schema accepts elements of unknown namespaces, but not an xsi:type
// that is not declared, which AVS3 MPDs have on that element.
package schema

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"path"
	"sync"

	"github.com/jacoelho/xsd"
	"github.com/jacoelho/xsd/xsderrors"
	"github.com/tobbee/dashcheck/report"
)

//go:embed xsd/*.xsd xsd/2nd-Ed-AMD1/*.xsd xsd/4th-AMD1/*.xsd
var xsdFiles embed.FS

//go:embed avs3.xsd
var avs3XSD []byte

// Older schema editions for Errors.
const (
	Edition2 = "2nd-Ed-AMD1" // ISO/IEC 23009-1:2014 with Amd 1 (UTCTiming)
	Edition4 = "4th-AMD1"    // ISO/IEC 23009-1:2019 with Amd 1
)

var (
	RuleWellFormed = report.Register(report.Rule{
		ID: "MPD-XML", Severity: report.Error,
		Desc:    "The MPD must be well-formed XML",
		SpecRef: "W3C XML 1.0",
	})
	RuleSchema = report.Register(report.Rule{
		ID: "MPD-XSD", Severity: report.Error,
		Desc:    "The MPD must validate against the DASH MPD XML schema",
		SpecRef: "ISO/IEC 23009-1 6th ed. DASH-MPD.xsd",
	})
)

var (
	enginesMu sync.Mutex
	engines   = map[string]*xsd.Engine{}
)

// source reads a schema file from dir, or else from the top directory with
// the shared xlink.xsd and xml.xsd.
func source(dir, name string) xsd.SchemaSource {
	name = path.Base(name)
	data, err := xsdFiles.ReadFile(path.Join("xsd", dir, name))
	if err != nil {
		// The resolver below reports a missing import through Compile.
		data, _ = xsdFiles.ReadFile("xsd/" + name)
	}
	return xsd.Bytes(name, data).WithResolver(
		func(base, location string) (xsd.SchemaSource, error) {
			return source(dir, location), nil
		})
}

// compiled returns the engine of a schema edition; "" is the 6th edition.
func compiled(edition string) (*xsd.Engine, error) {
	enginesMu.Lock()
	defer enginesMu.Unlock()
	if e, ok := engines[edition]; ok {
		return e, nil
	}
	e, err := xsd.Compile(source(edition, "DASH-MPD.xsd"), xsd.Bytes("avs3.xsd", avs3XSD))
	if err != nil {
		return nil, err
	}
	engines[edition] = e
	return e, nil
}

// MaxErrors limits the number of schema errors reported for one MPD.
const MaxErrors = 100

// Validate checks that data is well-formed and valid according to the schema.
func Validate(data []byte, mpdURL string) ([]report.Finding, error) {
	eng, err := compiled("")
	if err != nil {
		return nil, err
	}
	err = eng.ValidateWithOptions(bytes.NewReader(data), xsd.ValidateOptions{MaxErrors: MaxErrors})
	if err == nil {
		return nil, nil
	}
	var findings []report.Finding
	for _, e := range xsderrors.Flatten(err) {
		var xe *xsderrors.Error
		if !errors.As(e, &xe) {
			findings = append(findings, RuleSchema.New(report.Location{URL: mpdURL}, "%s", e.Error()))
			continue
		}
		rule := RuleSchema
		if xe.Code() == xsderrors.CodeValidationXML {
			rule = RuleWellFormed
		}
		loc := report.Location{URL: mpdURL, Line: int(xe.Line()), Col: int(xe.Column())}
		if xe.Path() != "/" {
			loc.Path = xe.Path()
		}
		findings = append(findings, rule.New(loc, "%s", message(xe)))
	}
	return findings, nil
}

// Errors validates data against an older schema edition and returns the
// errors with their line numbers.
func Errors(data []byte, edition string) ([]string, error) {
	eng, err := compiled(edition)
	if err != nil {
		return nil, err
	}
	err = eng.ValidateWithOptions(bytes.NewReader(data), xsd.ValidateOptions{MaxErrors: MaxErrors})
	if err == nil {
		return nil, nil
	}
	var msgs []string
	for _, e := range xsderrors.Flatten(err) {
		var xe *xsderrors.Error
		if errors.As(e, &xe) {
			msgs = append(msgs, fmt.Sprintf("line %d: %s", xe.Line(), message(xe)))
		} else {
			msgs = append(msgs, e.Error())
		}
	}
	return msgs, nil
}

// message combines the diagnostic message with its cause.
func message(xe *xsderrors.Error) string {
	msg := xe.Message()
	if c := xe.Cause(); c != nil {
		if msg != "" {
			msg += ": "
		}
		msg += c.Error()
	}
	return msg
}
