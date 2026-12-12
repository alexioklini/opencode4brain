package maildaten

import "strings"

// accountNames: the names of the accounts as Mail shows them (»iCloud«, »Google«), by the UUID
// a mailbox URL names. The index knows only the UUID; the names are in the accounts database of
// macOS, ~/Library/Accounts/Accounts4.sqlite, table ZACCOUNT (Core Data: Z_PK, ZIDENTIFIER =
// the UUID, ZACCOUNTDESCRIPTION, ZUSERNAME, ZPARENTACCOUNT → Z_PK of the account the mail account
// belongs to – an iCloud or Google account has its name there). Described in forensic references
// of macOS's accounts store (e.g. mac4n6.com »Accounts4.sqlite«); read best-effort: without it a
// mailbox's account is named by its UUID.
func (lib *Library) accountNames() map[string]string {
	out := map[string]string{}
	if lib.Accounts == "" {
		return out
	}
	db, err := openReadOnly(lib.Accounts)
	if err != nil {
		return out
	}
	defer db.close()
	ix := &index{db: db}
	cols, err := ix.columns("ZACCOUNT")
	if err != nil || !cols["z_pk"] || !cols["zidentifier"] || !cols["zaccountdescription"] {
		return out
	}
	user, parent := "''", "NULL"
	if cols["zusername"] {
		user = "COALESCE(ZUSERNAME,'')"
	}
	if cols["zparentaccount"] {
		parent = "ZPARENTACCOUNT"
	}
	r, err := db.query("SELECT Z_PK, COALESCE(ZIDENTIFIER,''), COALESCE(ZACCOUNTDESCRIPTION,''), " + user + ", " + parent + " FROM ZACCOUNT")
	if err != nil {
		return out
	}
	defer r.close()
	type acc struct {
		id, desc, user string
		parent         int64
	}
	byPK := map[int64]acc{}
	for {
		ok, err := r.next()
		if err != nil || !ok {
			break
		}
		a := acc{id: r.text(1), desc: strings.TrimSpace(r.text(2)), user: strings.TrimSpace(r.text(3))}
		if !r.null(4) {
			a.parent = r.int(4)
		}
		byPK[r.int(0)] = a
	}
	for _, a := range byPK {
		name := a.desc
		if p, ok := byPK[a.parent]; ok && p.desc != "" && name == "" {
			name = p.desc
		}
		if name == "" {
			name = a.user
		}
		if a.id != "" && name != "" {
			out[strings.ToUpper(a.id)] = clean(name)
		}
	}
	return out
}
