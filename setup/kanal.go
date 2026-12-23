package main

// The channel of a device that is set up – »stable« or »beta« – changed later: in the admin page
// (»Kanal«), with »brain-setup channel beta« or with »install --channel beta«. Each channel counts its
// states itself (stable 118 beside beta 285), and a device never takes an older state than the one it
// has; so on a change the number of the channel left is put aside and the other one's comes back. A
// device that was never on that channel starts at 0. An old state of the same channel stays refused.

import "time"

func knownChannel(c string) bool { return c == "stable" || c == betaChannel }

// toChannel: the state as it is on the other channel; what belonged to a state of the old one goes.
func (st *state) toChannel(from, to string) {
	if from == to {
		return
	}
	if st.Serials == nil {
		st.Serials = map[string]int64{}
	}
	st.Serials[from] = st.Serial
	st.Serial = st.Serials[to]
	delete(st.Serials, to)
	st.FailedSerial, st.FailedAt, st.FailedReason = 0, "", ""
}

// switchChannel changes the channel and brings the device to its state. Nothing is changed when the
// other channel cannot be read.
func switchChannel(e *env, to string) int {
	if !knownChannel(to) {
		e.say("✗ Kanal: stable oder beta")
		return exitProblem
	}
	set, st := e.loadSettings(), e.loadState()
	from := set.Channel
	if from == to {
		e.say("Das Gerät ist schon auf dem Kanal %s.", to)
		return exitOK
	}
	st.toChannel(from, to)
	m, _, err := loadManifest(set.Sources, to, st.Serial)
	if err != nil {
		e.say("✗ Kanal %s nicht erreichbar, es bleibt bei %s: %v", to, from, err)
		return exitProblem
	}
	if err := requireAdmin(e, adminFor(m, st)); err != nil {
		e.say("✗ %v", err)
		return exitProblem
	}
	if err := func() error {
		defer e.lockSettings()()
		set = e.loadSettings()
		set.Channel = to
		return e.saveSettings(set)
	}(); err != nil {
		e.say("✗ Einstellungen nicht gespeichert: %v", err)
		return exitProblem
	}
	st.LastRun = e.now().Format(time.RFC3339)
	e.saveState(st)
	e.say("✓ Kanal: %s → %s", from, to)
	return dispatch(e, []string{"update"})
}
