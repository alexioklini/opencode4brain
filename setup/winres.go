package main

// The icon of the Windows programs: Explorer, taskbar and the Run dialog show the icon a
// program carries as a resource. Go takes resources from a COFF object beside the sources
// (rsrc_windows_<arch>.syso); »brain-setup winicon« writes it from the drawn app icon, so the
// release needs no further tool. The build (build.mjs) makes it before the Windows programs
// and removes it afterwards. The same object carries the manifest: »asInvoker«, because
// Windows takes a program without one whose name holds »setup« for an installer and asks for
// administrator rights (»The requested operation requires elevation«) – brain-setup works in
// the user's own folders and must run as the user.

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
)

const (
	rtIcon      = 3
	rtGroupIcon = 14
	rtManifest  = 24
	langNeutral = 0x0409 // English (US), as resource compilers write it
)

var iconSizes = []int{16, 20, 24, 32, 40, 48, 64, 128, 256}

const windowsManifest = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3">
    <security>
      <requestedPrivileges>
        <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
      </requestedPrivileges>
    </security>
  </trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1">
    <application>
      <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
    </application>
  </compatibility>
</assembly>
`

// windowsIconObject is a COFF object with one .rsrc section: the app icon in every size
// (each a PNG, which Windows reads since Vista) and the group that names them.
func windowsIconObject(arch string) ([]byte, error) {
	var machine, relocType uint16
	switch arch {
	case "amd64":
		machine, relocType = 0x8664, 0x0003 // IMAGE_REL_AMD64_ADDR32NB
	case "arm64":
		machine, relocType = 0xaa64, 0x0002 // IMAGE_REL_ARM64_ADDR32NB
	default:
		return nil, fmt.Errorf("unbekannte Architektur %q", arch)
	}
	images := make([][]byte, len(iconSizes))
	for i, size := range iconSizes {
		images[i] = appIconPNG(size)
	}
	var group bytes.Buffer
	binary.Write(&group, binary.LittleEndian, []uint16{0, 1, uint16(len(images))})
	for i, size := range iconSizes {
		edge := byte(size)
		if size >= 256 {
			edge = 0
		}
		group.Write([]byte{edge, edge, 0, 0})
		binary.Write(&group, binary.LittleEndian, uint16(1))  // planes
		binary.Write(&group, binary.LittleEndian, uint16(32)) // bits per pixel
		binary.Write(&group, binary.LittleEndian, uint32(len(images[i])))
		binary.Write(&group, binary.LittleEndian, uint16(i+1)) // id of the RT_ICON
	}

	// The tree: type → name (id) → language → data entry. Every directory is a 16-byte head
	// and 8 bytes per entry; the data entries follow, then the data.
	type leaf struct {
		typ, id uint16
		data    []byte
	}
	var leaves []leaf
	for i, img := range images {
		leaves = append(leaves, leaf{rtIcon, uint16(i + 1), img})
	}
	leaves = append(leaves, leaf{rtGroupIcon, 1, group.Bytes()})
	leaves = append(leaves, leaf{rtManifest, 1, []byte(windowsManifest)})

	const head, entry, dataEntry = 16, 8, 16
	types := []uint16{rtIcon, rtGroupIcon, rtManifest} // ascending, as Windows searches them
	byType := map[uint16][]int{}
	for i, l := range leaves {
		byType[l.typ] = append(byType[l.typ], i)
	}
	// Offsets: root, the type directories, the language directories, data entries, data.
	size := head + entry*len(types)
	typeDir := map[uint16]int{}
	for _, t := range types {
		typeDir[t] = size
		size += head + entry*len(byType[t])
	}
	langDir := make([]int, len(leaves))
	for i := range leaves {
		langDir[i] = size
		size += head + entry
	}
	dataEntryAt := make([]int, len(leaves))
	for i := range leaves {
		dataEntryAt[i] = size
		size += dataEntry
	}
	dataAt := make([]int, len(leaves))
	for i, l := range leaves {
		size = (size + 7) &^ 7
		dataAt[i] = size
		size += len(l.data)
	}
	section := make([]byte, (size+7)&^7)
	put16 := func(at int, v uint16) { binary.LittleEndian.PutUint16(section[at:], v) }
	put32 := func(at int, v uint32) { binary.LittleEndian.PutUint32(section[at:], v) }
	directory := func(at, count int) { put16(at+14, uint16(count)) } // id entries only
	const subdir = 0x80000000

	directory(0, len(types))
	for i, t := range types {
		put32(head+entry*i, uint32(t))
		put32(head+entry*i+4, subdir|uint32(typeDir[t]))
		directory(typeDir[t], len(byType[t]))
		for j, li := range byType[t] {
			at := typeDir[t] + head + entry*j
			put32(at, uint32(leaves[li].id))
			put32(at+4, subdir|uint32(langDir[li]))
		}
	}
	var relocs []uint32
	for i, l := range leaves {
		directory(langDir[i], 1)
		put32(langDir[i]+head, langNeutral)
		put32(langDir[i]+head+4, uint32(dataEntryAt[i]))
		put32(dataEntryAt[i], uint32(dataAt[i])) // made an address by the linker
		put32(dataEntryAt[i]+4, uint32(len(l.data)))
		relocs = append(relocs, uint32(dataEntryAt[i]))
		copy(section[dataAt[i]:], l.data)
	}

	// COFF: file header, one section header, the section, its relocations, one symbol, an
	// empty string table.
	const fileHeader, sectionHeader = 20, 40
	rawAt := fileHeader + sectionHeader
	relocAt := rawAt + len(section)
	symbolsAt := relocAt + 10*len(relocs)
	var out bytes.Buffer
	w := func(v any) { binary.Write(&out, binary.LittleEndian, v) }
	w(machine)
	w(uint16(1))         // sections
	w(uint32(0))         // time stamp: the same bytes for the same icon
	w(uint32(symbolsAt)) // symbol table
	w(uint32(1))         // symbols
	w(uint16(0))         // optional header
	w(uint16(0))         // characteristics
	out.WriteString(".rsrc\x00\x00\x00")
	w(uint32(0)) // virtual size
	w(uint32(0)) // virtual address
	w(uint32(len(section)))
	w(uint32(rawAt))
	w(uint32(relocAt))
	w(uint32(0)) // line numbers
	w(uint16(len(relocs)))
	w(uint16(0))
	w(uint32(0x40000040)) // initialized data, readable
	out.Write(section)
	for _, r := range relocs {
		w(r)         // where in the section
		w(uint32(0)) // symbol 0: the section itself
		w(relocType)
	}
	out.WriteString(".rsrc\x00\x00\x00")
	w(uint32(0))     // value
	w(uint16(1))     // section number
	w(uint16(0))     // type
	out.WriteByte(3) // static
	out.WriteByte(0) // no auxiliary symbols
	w(uint32(4))     // string table: only its size
	return out.Bytes(), nil
}

// winIconCommand: brain-setup winicon <file.syso> <amd64|arm64> (for the release).
func winIconCommand(e *env, o *options) int {
	if len(o.values) != 2 {
		fmt.Fprintln(e.out, "brain-setup winicon <Datei.syso> <amd64|arm64>")
		return exitProblem
	}
	data, err := windowsIconObject(o.values[1])
	if err == nil {
		err = os.WriteFile(o.values[0], data, 0o644)
	}
	if err != nil {
		fmt.Fprintln(e.out, err)
		return exitProblem
	}
	return exitOK
}
