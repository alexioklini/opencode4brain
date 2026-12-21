package main

import "testing"

// The macOS open panel of the chat's »+« has no title (Beta 258, mac-test): »Öffnen« and
// »Abbrechen« together count for the file dialog, never for the folder dialog.
func TestDialogOpenUntitledPanel(t *testing.T) {
	box := func(s string) textBox { return textBox{Text: s, Width: 80, Height: 20} }
	panel := []textBox{box("Dokumente"), box("Abbrechen"), box("Öffnen")}
	if !dialogOpen(panel, fileDialog) {
		t.Fatal("open panel without title not seen as the file dialog")
	}
	if dialogOpen(panel, folderDialog) {
		t.Fatal("open panel taken for the folder dialog")
	}
	if dialogOpen([]textBox{box("Abbrechen")}, fileDialog) {
		t.Fatal("a lone »Abbrechen« taken for the file dialog")
	}
	if !dialogOpen([]textBox{box("File name"), box("Cancel")}, folderDialog) {
		t.Fatal("Windows file dialog marks no longer seen")
	}
}
