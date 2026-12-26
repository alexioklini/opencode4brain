// Package abnahme carries the cases of every area into the host's GUI driver (gui/), so that a
// single file on the iMac knows them: bereiche.json, <area>/faelle.json and the made-up texts.
package abnahme

import "embed"

//go:embed bereiche.json vergleich.json */faelle.json */daten/bank.json
var Files embed.FS
