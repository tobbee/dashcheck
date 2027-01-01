# dashcheck

A DASH conformance checker in Go that runs as a CLI and in the browser (wasm),
meant to replace the DASH-IF Conformance tool. See README.md for the overview.

## Design rules

- No check does I/O or reads the clock. Everything goes through `fetch.Fetcher`
  and `clock.Clock`, so checks are identical in the CLI and the browser and can
  be tested with test servers and fixed clocks.
- `fetch/js.go` must not import `net/http` (it adds about 7 MB to the wasm).
- The page counts visits and checks with GoatCounter by calling its /count
  endpoint from `web/app.js`, not with count.js, which also sends the query
  string. Never send the query string or an MPD URL: `?url=` holds one.
  Run `make check`, which also lints the js/wasm build.
- Each check is a `report.Rule` registered in a package-level var, with a stable
  ID and a spec reference. Prefixes: `MPD-` (mpdcheck), `ADDR-` (addressing),
  `INIT-`, `SEG-`, `XCHK-` (segcheck), `LIVE-`, `HTTP-` (runner), `CLOCK-`.
- Severity follows the spec wording: SHALL is an error, SHOULD a warning,
  information is info. MAY statements are not checked (n/a in the inventory).
- Representations come from `addressing.Reps`, which resolves inheritance
  (profiles, templates, codecs, ATO/ATC, ...). Add fields there rather than
  re-deriving inherited values in each rule.
- Rules that need to know whether an attribute is present, or attributes the
  dash-mpd model does not keep, use the raw tree in `mpdcheck/rawxml.go`.
- Gate profile-specific rules on the effective @profiles (`Rep.Profiles`, or
  `md.Profiles` and `effective` in mpdcheck), so that `-profiles` works: the
  `spec` package rewrites @profiles of the parsed MPD for the user's choice.
  Gates on other signals (CMAF brands, chunking) must honour
  `Rep.OnlyProfiles`. A new profile family goes into `spec.Profiles`.

## Porting DASH-IF checks

The inventory of all 408 upstream checks is `docs/dashif-checks.json`, at
upstream commit e311ec6e12b21394355fd1749101590400e31cbb (2026-10-16).

1. Read the upstream code at that commit, for example
   `gh api -H 'Accept: application/vnd.github.raw' "repos/Dash-Industry-Forum/DASH-IF-Conformance/contents/<path>?ref=e311ec6e12b21394355fd1749101590400e31cbb"`
   (or the local clone in `references/`). Port the intended rule, not the
   upstream bugs, and check the rule text and clause number in the spec
   (see Standards below): many upstream rules are outdated or stricter than the spec.
2. Write the rule and a table-driven test: a valid fixture MPD plus one
   mutation per case. Filter `MPD-XSD` when a mutation is schema-invalid on purpose.
3. Run it on real streams to catch false positives (see below).
4. Record the status with `tools/set-status.py` and note every difference from
   upstream, then `go test ./internal/coverage -update`. Run it after adding or
   changing any rule too: it also regenerates `docs/rules.md`, the list of all
   rules, where those without an upstream check are marked **dashcheck**.
5. Add every upstream bug found to `docs/dashif-upstream-bugs.md` right away,
   with a commit-pinned link, problem, effect and fix.
6. Commit one area per commit (see the user's commit rules).

Remaining at the last update: only DVB-34 in part: the SCTE-35 splice time is an
MPEG-2 TS PTS without a known relation to the media timeline (see the coverage notes).
Rules for specifications that MPDs do not signal, and conventions that no spec
requires, are opt-in options (`-hls-interop` for CTA-5005, `-sequence-numbers`).
Segment Sequences (@k, $SubNumber$) are addressed as Partial Segments
(`Segment.Partial`, `SubNumber`); SegmentTimeline duration patterns (S@p,
S@ssp) and the URL parameters of Annex I are not addressed yet (ADDR-UNSUPPORTED).
`docs/dashif-coverage.md` has the current numbers.

## Standards

The texts of the specifications are not part of the repository; the
maintainer's own Claude Code instructions say where they are and how to
search them. Never commit specification text, and do not quote it in code,
docs, commit messages, PRs or issues: cite clause and table numbers and
paraphrase. Clause and table numbers follow the published editions, for
ISO/IEC 23009-1 the 6th edition of 2026.

MPD update rules (`mpdcheck/update.go`) compare two fetches of a dynamic MPD;
the runner refetches it (`update.go`, `-updates`). Put further two-version
rules there.

## Commands

```sh
go test ./...                          # all tests
make check                             # golangci-lint, including js/wasm
go test ./internal/coverage -update    # regenerate docs/dashif-coverage.md and docs/rules.md
go build -o out/dashcheck ./cmd/dashcheck && out/dashcheck -n 2 <MPD URL>
make serve PORT=8090                   # browser UI on http://localhost:8090
```

Add user-visible changes to CHANGELOG.md under [Unreleased]. The version comes
from the git tag (`internal.Version`); a release is a CHANGELOG section and a
`vX.Y.Z` tag, with the section as the GitHub release notes. In CHANGELOG.md, PR
descriptions and release notes, write attributes as code (`@width`): GitHub
reads a bare @width as a mention, notifies that user and lists them as a
contributor of the release. The pre-commit hook (`make pre-commit-install`) runs gofmt,
golangci-lint and the tests; its venv is `.venv`, since Go would see the Go file
pre-commit ships in a `venv/` directory as a package.

## Test streams

- livesim2 live: `https://livesim2.dashif.org/livesim2/testpic_2s/Manifest.mpd`,
  with URL options `segtimeline_1/`, `chunkdur_0.25/ato_7/testpic4_8s/Manifest300.mpd`
  (low latency), `periods_60/`, `utc_none/`, and faults `timeoffset_10/`,
  `timeoffset_-10/`, `statuscode_[{cycle:2,rsq:0,code:404,rep:V300}]/` (URL-encode the brackets).
- Segment Sequence Representations (SSR): livesim2
  `ssras_2,1/chunkdurssr_2,1/testpic_2s_low_delay/Manifest.mpd`. With
  `chunkdurssr_2,0.5`, Partial Segments 1 and 3 start without an IDR picture
  although SegmentSequenceProperties signals SAP type 1 (SEG-SSR-SAP), and the
  Partial Segments of the sequence in progress get 425 (HTTP-SEGMENT).
- On-demand with sidx: `https://storage.googleapis.com/shaka-demo-assets/angel-one/dash.mpd`.
- CMAF: `https://dash.akamaized.net/WAVE/vectors/cfhd_sets/12.5_25_50/t1/2022-10-17/stream.mpd`.
- DVB-DASH: `https://rdmedia.bbc.co.uk/testcard/vod/manifests/avc-full.mpd`
  and `.../testcard/simulcast/manifests/avc-full.mpd` (live).
- DVB AVS3: `https://dvb.org/specifications/verification-validation/avs3-video-test-content/`
  has zip files to download after filling in a form (No18 SDR, No22 PQ10, No24 HLG10). They use the
  descriptor scheme of T/AI 109.6, not that of TS 103 285, lack a DVB live or on-demand profile
  (MPD-DVB-PROFILE), have minor_version 1 (SEG-CMAF-MINORVERSION), and get MPD-XSD errors since the
  AVS3 extension schema for LibraryDependency is not bundled.
- DASH-IF IOP: `https://dash.akamaized.net/dash264/TestCasesIOP41/MultiTrack/alternative_content/1/manifest_alternative_content_live.mpd`.
- Encrypted: `https://media.axprod.net/TestVectors/v7-MultiDRM-MultiKey-MultiPeriod/Manifest_1080p.mpd`
  (also `v7-MultiDRM-SingleKey/`, `v9-MultiFormat/Encrypted_Cbcs/`), and livesim2 Clear Key
  `eccp_cbcs/testpic_2s/Manifest.mpd` and `eccp_cenc/`. Faulty:
  `https://storage.googleapis.com/shaka-demo-assets/angel-one-widevine/dash.mpd` has the cmfc
  brand, but a clear sample entry for its clear lead (SEG-CMAF-SINF; the first subsegment is clear),
  `https://storage.googleapis.com/wvmedia/cenc/h264/tears/tears.mpd` gives one
  cenc:default_KID for Representations with different keys (XCHK-CP-KID), and
  `https://test.playready.microsoft.com/media/dash/APPLEENC_CBCS_BBB_1080p/1080p.mpd`
  signals cenc and a KID for cbcs content with a zero tenc KID (XCHK-CP-SCHEME, XCHK-CP-KID).

## Known quirks of the dependencies

- dash-mpd's XML parser accepts malformed XML; the schema check catches it.
- dash-mpd reads a month as 30 days and a year as 360 days in xs:duration values (DASH-IF IOP v4.3 3.2.7.4).
- dash-mpd reads absent booleans and numbers as their zero value; use the raw tree.
- mp4ff's `Sample.IsSync` requires `sample_depends_on` = 2; use `segcheck.isSync`.
- When editing with scripted search and replace, remember that gofmt realigns
  struct fields and composite literals after earlier edits.
