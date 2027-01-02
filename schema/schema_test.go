package schema

import (
	"os"
	"strings"
	"testing"
)

func TestValidate(t *testing.T) {
	valid, err := os.ReadFile("../testdata/testpic_2s/Manifest.mpd")
	if err != nil {
		t.Fatal(err)
	}
	malformed, err := os.ReadFile("../testdata/malformed.mpd")
	if err != nil {
		t.Fatal(err)
	}
	badAttrs := strings.Replace(string(valid), `minBufferTime="PT2S"`, `minBufferTime="2s"`, 1)
	badAttrs = strings.Replace(badAttrs, `<Period id="one"`, `<Period foo="bar" id="one"`, 1)

	cases := []struct {
		name      string
		data      []byte
		wantRules []string
		wantLine  int
	}{
		{"valid", valid, nil, 0},
		{"malformed", malformed, []string{"MPD-XML"}, 2},
		{"bad attributes", []byte(badAttrs), []string{"MPD-XSD", "MPD-XSD"}, 2},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			findings, err := Validate(c.data, "test.mpd")
			if err != nil {
				t.Fatal(err)
			}
			if len(findings) != len(c.wantRules) {
				t.Fatalf("got %d findings, want %d: %v", len(findings), len(c.wantRules), findings)
			}
			for i, f := range findings {
				if f.Rule != c.wantRules[i] {
					t.Errorf("finding %d: rule %s, want %s", i, f.Rule, c.wantRules[i])
				}
			}
			if len(findings) > 0 && findings[0].Location.Line != c.wantLine {
				t.Errorf("first finding on line %d, want %d", findings[0].Location.Line, c.wantLine)
			}
		})
	}
}

// TestMutations checks schema errors in variants of a valid MPD: the message
// and the element path of the first error, or that a variant is valid.
func TestMutations(t *testing.T) {
	data, err := os.ReadFile("../testdata/testpic_2s/Manifest.mpd")
	if err != nil {
		t.Fatal(err)
	}
	valid := string(data)
	const (
		period = `<Period id="one" start="PT0S">`
		xlink  = `xmlns:xlink="http://www.w3.org/1999/xlink"`
		remote = `<Period id="remote" xlink:href="https://example.com/period.xml" ` + xlink
	)
	cases := []struct {
		name     string
		old, new string
		wantMsg  string // "" for a valid MPD
		wantPath string
	}{
		{name: "unknown element", old: period, new: period + `<Foo/>`,
			wantMsg: `unexpected child element "{urn:mpeg:dash:schema:mpd:2011}Foo"`, wantPath: "/MPD/Period"},
		{name: "element order", old: `</Period>`, new: `<BaseURL>a/</BaseURL></Period>`,
			wantMsg: `unexpected child element "{urn:mpeg:dash:schema:mpd:2011}BaseURL"`, wantPath: "/MPD/Period"},
		{name: "MPD child order", old: `<ProgramInformation>`,
			new:     `<ServiceDescription id="0"><Latency target="3000"/></ServiceDescription><ProgramInformation>`,
			wantMsg: `unexpected child element "{urn:mpeg:dash:schema:mpd:2011}ProgramInformation"`, wantPath: "/MPD"},
		{name: "other namespace before DASH elements", old: period, new: period + `<x:Foo xmlns:x="urn:example"/>`,
			wantMsg: `unexpected child element "{urn:mpeg:dash:schema:mpd:2011}AdaptationSet"`, wantPath: "/MPD/Period"},
		{name: "not a decimal", old: `bandwidth="48000"`, new: `bandwidth="abc"`,
			wantMsg: `invalid attribute "bandwidth": value "abc" is not valid for xs:unsignedInt: invalid integer`, wantPath: "/MPD/Period/AdaptationSet/Representation"},
		{name: "not a duration", old: `mediaPresentationDuration="PT8S"`, new: `mediaPresentationDuration="8S"`,
			wantMsg: `invalid attribute "mediaPresentationDuration": value "8S" is not valid for xs:duration: invalid duration`, wantPath: "/MPD"},
		{name: "not a boolean", old: `segmentAlignment="true"`, new: `segmentAlignment="maybe"`,
			wantMsg: `invalid attribute "segmentAlignment": value "maybe" is not valid for xs:boolean: invalid boolean`, wantPath: "/MPD/Period/AdaptationSet"},
		{name: "not in the enumeration", old: `type="static"`, new: `type="live"`,
			wantMsg: `invalid attribute "type": value "live" is not one of ["static", "dynamic", "list"]`, wantPath: "/MPD"},
		{name: "above the maximum", old: `startWithSAP="1"`, new: `startWithSAP="9"`,
			wantMsg: `invalid attribute "startWithSAP": value "9" does not satisfy maxInclusive "6"`, wantPath: "/MPD/Period/AdaptationSet"},
		{name: "no Representation@id", old: `<Representation id="A48" `, new: `<Representation `,
			wantMsg: `missing required attribute "id"`, wantPath: "/MPD/Period/AdaptationSet/Representation"},
		{name: "no Representation@bandwidth", old: ` bandwidth="48000"`, new: ``,
			wantMsg: `missing required attribute "bandwidth"`, wantPath: "/MPD/Period/AdaptationSet/Representation"},
		{name: "undeclared attribute", old: ` id="base"`, new: ` id="base" foo="bar"`,
			wantMsg: `attribute "foo" is not allowed`, wantPath: "/MPD"},
		{name: "no DASH namespace", old: ` xmlns="urn:mpeg:dash:schema:mpd:2011"`, new: ``,
			wantMsg: `root element "MPD" has no global declaration`, wantPath: ""},
		{name: "xlink:type not simple", old: period, new: remote + ` xlink:type="extended"/>` + period,
			wantMsg: `attribute "{http://www.w3.org/1999/xlink}type" has value "extended"; expected fixed value "simple"`, wantPath: "/MPD/Period"},
		{name: "xlink:show not embed", old: period, new: remote + ` xlink:show="new"/>` + period,
			wantMsg: `attribute "{http://www.w3.org/1999/xlink}show" has value "new"; expected fixed value "embed"`, wantPath: "/MPD/Period"},
		{name: "xlink:actuate not in the enumeration", old: period, new: remote + ` xlink:actuate="bogus"/>` + period,
			wantMsg: `invalid attribute "{http://www.w3.org/1999/xlink}actuate": value "bogus" is not one of`, wantPath: "/MPD/Period"},
		{name: "empty xlink:role", old: period, new: remote + ` xlink:role=""/>` + period,
			wantMsg: `invalid wildcard attribute "{http://www.w3.org/1999/xlink}role": value "" has length 0 characters; expected at least 1`, wantPath: "/MPD/Period"},

		{name: "valid", old: ``, new: ``},
		{name: "other namespace after DASH elements", old: `</Period>`, new: `<x:Foo xmlns:x="urn:example"/></Period>`},
		{name: "attribute in other namespace", old: ` id="base"`, new: ` id="base" xmlns:x="urn:example" x:foo="1"`},
		{name: "DVB BaseURL attributes", old: period,
			new: period + `<BaseURL xmlns:dvb="urn:dvb:dash-extensions:2014-1" dvb:priority="1" dvb:weight="1">a/</BaseURL>`},
		{name: "remote Period", old: period, new: remote + ` xlink:actuate="onLoad"/>` + period},
		{name: "xlink:type with whitespace", old: period, new: remote + ` xlink:type=" simple "/>` + period},
		{name: "ServiceDescription", old: period,
			new: `<ServiceDescription id="0"><Latency target="3000"/></ServiceDescription>` + period},
		{name: "ContentSteering with a list of default service locations", old: `</MPD>`,
			new: `<ContentSteering defaultServiceLocation="alpha beta">https://steering.example.com/</ContentSteering></MPD>`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(valid, c.old) {
				t.Fatalf("test MPD lacks %q", c.old)
			}
			findings, err := Validate([]byte(strings.Replace(valid, c.old, c.new, 1)), "test.mpd")
			if err != nil {
				t.Fatal(err)
			}
			if c.wantMsg == "" {
				if len(findings) > 0 {
					t.Errorf("valid MPD: %v", findings)
				}
				return
			}
			if len(findings) == 0 {
				t.Fatalf("no error, want %q", c.wantMsg)
			}
			f := findings[0]
			if f.Rule != "MPD-XSD" || !strings.Contains(f.Message, c.wantMsg) || f.Location.Path != c.wantPath {
				t.Errorf("got %s %q at %q, want MPD-XSD %q at %q", f.Rule, f.Message, f.Location.Path, c.wantMsg, c.wantPath)
			}
		})
	}
}

// TestAVS3LibraryDependency checks the AVS3 extension element in all schema
// editions.
func TestAVS3LibraryDependency(t *testing.T) {
	data, err := os.ReadFile("../testdata/testpic_2s/Manifest.mpd")
	if err != nil {
		t.Fatal(err)
	}
	const (
		typed = `<avs3:LibraryDependency xsi:type="avs3:LibraryDependencyType" `
		info  = `<avs3:LibraryInfo library_pid="0" segmentURL="lib/1.m4s"/>`
	)
	cases := []struct {
		name    string
		element string
		wantMsg string // "" for a valid MPD
	}{
		{"independent stream", typed + `library_dependency_idc="0"/>`, ""},
		{"without xsi:type", `<avs3:LibraryDependency library_dependency_idc="0"/>`, ""},
		{"library pictures", typed + `library_dependency_idc="1">` + info + info + `</avs3:LibraryDependency>`, ""},
		{"no library_dependency_idc", typed + `/>`, `missing required attribute "library_dependency_idc"`},
		{"library_dependency_idc not an integer", typed + `library_dependency_idc="x"/>`,
			`invalid attribute "library_dependency_idc": value "x" is not valid for xs:unsignedByte`},
		{"no segmentURL", typed + `library_dependency_idc="1"><avs3:LibraryInfo library_pid="0"/></avs3:LibraryDependency>`,
			`missing required attribute "segmentURL"`},
		{"unknown type", `<avs3:LibraryDependency xsi:type="avs3:OtherType" library_dependency_idc="0"/>`, `OtherType`},
	}
	for _, c := range cases {
		mpd := strings.Replace(string(data), `</Representation>`,
			`<EssentialProperty schemeIdUri="urn:avs:avs3:p6:2022:LibraryDependency" xmlns:avs3="urn:avs:avs3:p6:2022">`+
				c.element+`</EssentialProperty></Representation>`, 1)
		for _, edition := range []string{"", Edition4, Edition2} {
			t.Run(c.name+" "+edition, func(t *testing.T) {
				msgs, err := Errors([]byte(mpd), edition)
				if err != nil {
					t.Fatal(err)
				}
				if c.wantMsg == "" {
					if len(msgs) > 0 {
						t.Errorf("valid MPD: %v", msgs)
					}
					return
				}
				if len(msgs) == 0 || !strings.Contains(msgs[0], c.wantMsg) {
					t.Errorf("got %v, want %q", msgs, c.wantMsg)
				}
			})
		}
	}
}
