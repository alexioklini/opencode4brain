//go:build !windows

package main

func newOutlook() (Source, error) {
	return nil, fail("nicht-installiert", "Outlook über sein Objektmodell gibt es nur unter Windows. Auf dem Mac: --quelle apple oder graph.")
}
