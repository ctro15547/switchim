package ime

import (
	_ "embed"
)

// JXA scripts driving the private Carbon TIS APIs via /usr/bin/osascript.
// Verified on this machine: read current, enumerate enabled sources, and
// select-by-ID all work with zero permissions and zero third-party deps.
//
// Bridge notes (hard-won): the property constants kTISPropertyInputSourceID /
// kTISPropertyLocalizedName ARE exposed by ObjC.import('Carbon'), but
// kTISPropertyInputSourceKind is NOT (passing undefined crashes osascript
// with SIGTRAP). CFStringRef results must go through
// ObjC.castRefToObject(x).js; lists come back as an object proxy exposing
// .count and .objectAtIndex(i).

//go:embed scripts/get_current.jxa
var scriptGetCurrent string

//go:embed scripts/list_enabled.jxa
var scriptListEnabled string

//go:embed scripts/select_source.jxa
var scriptSelectSource string
