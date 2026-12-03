package main

// The time zone database inside the program: Windows has none Go can read, so every zone
// (Europe/Vienna) was »unbekannt« there.
import _ "time/tzdata"
