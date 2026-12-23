package main

// OnBase Workflow: life cycles (lifecycle) with their queues (lcstate, lcxstate), the history of
// every document's way through them (wflog: one row per stay in a queue, from entrytime to exittime,
// statenumto the next queue; a stay that has not ended carries OnBase's empty date 1964-01-01), the
// current place (itemlc) and the log of what Workflow did (wftransactionlog: actions, rules, tasks).

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// open: a stay in a queue that has not ended (OnBase writes 1964-01-01 for an empty date).
const stillOpen = "w.exittime < '19700101'"

type workflow struct {
	num  int64
	name string
}

// resolveWorkflows: life cycles by number, exact name, or part of the name.
func resolveWorkflows(ctx context.Context, q querier, c *config, ref string) ([]workflow, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, refused{"Name the workflow (its name or part of it as in onbase_workflows, or its number)."}
	}
	s := c.SQL.Schema
	get := func(cond string, arg any) ([]workflow, error) {
		_, rows, _, err := q.query(ctx, "SELECT lcnum, RTRIM(lifecyclename) FROM "+s+".lifecycle WHERE "+cond+" ORDER BY lifecyclename", []any{arg}, 50)
		if err != nil {
			return nil, err
		}
		var out []workflow
		for _, r := range rows {
			out = append(out, workflow{toInt(r[0]), cell(r[1], 200)})
		}
		return out, nil
	}
	if digits.MatchString(ref) {
		n, _ := strconv.ParseInt(ref, 10, 64)
		wf, err := get("lcnum = ?", n)
		if err != nil || len(wf) > 0 {
			return wf, err
		}
	}
	wf, err := get("UPPER(RTRIM(lifecyclename)) = UPPER(?)", ref)
	if err != nil || len(wf) > 0 {
		return wf, err
	}
	wf, err = get("lifecyclename LIKE ?", likeAny(ref))
	if err != nil {
		return nil, err
	}
	if len(wf) == 0 {
		return nil, refused{fmt.Sprintf("No workflow %q. List them with onbase_workflows.", ref)}
	}
	return wf, nil
}

func nums(wf []workflow) (string, []any) {
	marks := make([]string, len(wf))
	args := make([]any, len(wf))
	for i, w := range wf {
		marks[i], args[i] = "?", w.num
	}
	return strings.Join(marks, ", "), args
}

func names(wf []workflow) string {
	out := make([]string, len(wf))
	for i, w := range wf {
		out[i] = w.name
	}
	return strings.Join(out, ", ")
}

// qWorkflows: the life cycles with their number of queues, documents in them now and the last entry.
func qWorkflows(schema string, search bool) string {
	cond := ""
	if search {
		cond = "WHERE l.lifecyclename LIKE ?"
	}
	return fmt.Sprintf(`SELECT l.lcnum AS number, RTRIM(l.lifecyclename) AS workflow,
 (SELECT COUNT(*) FROM %[1]s.lcxstate x WHERE x.lcnum = l.lcnum) AS queues,
 COALESCE(a.open_now, 0) AS documents_in_it_now, a.last_entry
FROM %[1]s.lifecycle l
LEFT JOIN (SELECT w.lcnum, SUM(CASE WHEN %[2]s THEN 1 ELSE 0 END) AS open_now, MAX(w.entrytime) AS last_entry
  FROM %[1]s.wflog w GROUP BY w.lcnum) a ON a.lcnum = l.lcnum
%[3]s
ORDER BY l.lifecyclename`, schema, stillOpen, cond)
}

// qWorkflowStatus: per queue of the workflows the documents in it now, the oldest of them, and since
// a day the entries and the average stay of those that left.
func qWorkflowStatus(schema, in string) string {
	return fmt.Sprintf(`SELECT RTRIM(l.lifecyclename) AS workflow, RTRIM(s.statename) AS queue,
 SUM(CASE WHEN w.itemnum IS NOT NULL AND %[2]s THEN 1 ELSE 0 END) AS in_queue_now,
 MIN(CASE WHEN %[2]s THEN w.entrytime END) AS oldest_waiting_since,
 SUM(CASE WHEN w.entrytime >= ? THEN 1 ELSE 0 END) AS entries_since,
 CAST(AVG(CASE WHEN w.entrytime >= ? AND NOT %[2]s THEN CAST(DATEDIFF(minute, w.entrytime, w.exittime) AS float) END) / 60 AS decimal(12, 1)) AS avg_hours_in_queue
FROM %[1]s.lcxstate x JOIN %[1]s.lcstate s ON s.statenum = x.statenum JOIN %[1]s.lifecycle l ON l.lcnum = x.lcnum
LEFT JOIN %[1]s.wflog w ON w.lcnum = x.lcnum AND w.statenum = x.statenum AND (w.entrytime >= ? OR %[2]s)
WHERE x.lcnum IN (%[3]s)
GROUP BY l.lifecyclename, s.statename, x.seqnum, x.statenum
ORDER BY l.lifecyclename, x.seqnum, s.statename`, schema, stillOpen, in)
}

// qQueue: the documents in a workflow's queues now, longest waiting first.
func qQueue(schema, in string, conds []string, n int) string {
	extra := ""
	if len(conds) > 0 {
		extra = " AND " + strings.Join(conds, " AND ")
	}
	return fmt.Sprintf(`SELECT TOP (%[5]d) w.itemnum, RTRIM(d.itemtypename) AS doctype, RTRIM(i.itemname) AS title,
 RTRIM(l.lifecyclename) AS workflow, RTRIM(s.statename) AS queue, w.entrytime AS in_queue_since,
 DATEDIFF(day, w.entrytime, GETDATE()) AS days_waiting, RTRIM(u.username) AS moved_there_by
FROM %[1]s.wflog w JOIN %[1]s.itemdata i ON i.itemnum = w.itemnum JOIN %[1]s.doctype d ON d.itemtypenum = i.itemtypenum
JOIN %[1]s.lcstate s ON s.statenum = w.statenum JOIN %[1]s.lifecycle l ON l.lcnum = w.lcnum
LEFT JOIN %[1]s.useraccount u ON u.usernum = w.usernum
WHERE w.lcnum IN (%[3]s) AND %[2]s%[4]s
ORDER BY w.entrytime`, schema, stillOpen, in, extra, n+1)
}

// qHistory: a document's way through Workflow, in time order.
func qHistory(schema string) string {
	return fmt.Sprintf(`SELECT RTRIM(l.lifecyclename) AS workflow, RTRIM(s.statename) AS queue, w.entrytime AS entered,
 CASE WHEN %[2]s THEN NULL ELSE w.exittime END AS left_at,
 CASE WHEN %[2]s THEN '(still here)' ELSE RTRIM(s2.statename) END AS next_queue,
 RTRIM(u.username) AS moved_in_by, RTRIM(ue.username) AS moved_on_by,
 CAST(DATEDIFF(minute, w.entrytime, CASE WHEN %[2]s THEN GETDATE() ELSE w.exittime END) / 60.0 AS decimal(12, 1)) AS hours
FROM %[1]s.wflog w JOIN %[1]s.lifecycle l ON l.lcnum = w.lcnum JOIN %[1]s.lcstate s ON s.statenum = w.statenum
LEFT JOIN %[1]s.lcstate s2 ON s2.statenum = w.statenumto
LEFT JOIN %[1]s.useraccount u ON u.usernum = w.usernum LEFT JOIN %[1]s.useraccount ue ON ue.usernum = w.exitusernum
WHERE w.itemnum = ?
ORDER BY w.entrytime, w.lcnum`, schema, stillOpen)
}

// qCurrent: where Workflow holds the document now, and to whom it is assigned.
func qCurrent(schema string) string {
	return fmt.Sprintf(`SELECT RTRIM(l.lifecyclename) AS workflow, RTRIM(s.statename) AS queue, x.transdate AS since,
 RTRIM(u.username) AS moved_by, RTRIM(au.username) AS assigned_to_user, x.assignedtogroup AS assigned_to_group
FROM %[1]s.itemlc x JOIN %[1]s.lifecycle l ON l.lcnum = x.lcnum JOIN %[1]s.lcstate s ON s.statenum = x.statenum
LEFT JOIN %[1]s.useraccount u ON u.usernum = x.usernum LEFT JOIN %[1]s.useraccount au ON au.usernum = x.assignedtouser
WHERE x.itemnum = ?
ORDER BY l.lifecyclename`, schema)
}

// qActions: what Workflow did with the document (actions, rules, tasks), with messages.
func qActions(schema string, n int) string {
	return fmt.Sprintf(`SELECT TOP (%[2]d) t.logdate AS at, RTRIM(l.lifecyclename) AS workflow, RTRIM(s.statename) AS queue,
 RTRIM(t.objectname) AS step, t.objecttype AS step_type, RTRIM(u.username) AS by_user, RTRIM(m.wfmessage) AS message
FROM %[1]s.wftransactionlog t LEFT JOIN %[1]s.lifecycle l ON l.lcnum = t.lcnum LEFT JOIN %[1]s.lcstate s ON s.statenum = t.statenum
LEFT JOIN %[1]s.useraccount u ON u.usernum = t.usernum LEFT JOIN %[1]s.wftransactionmsg m ON m.wftransactionnum = t.wftransactionnum
WHERE t.itemnum = ?
ORDER BY t.logdate DESC, t.wftransactionnum DESC`, schema, n+1)
}

// qCustomerWorkflows: per document of a customer and workflow: first entry, last movement, steps, the
// queue it waits in now (empty when it has left the workflow) and the last queue it reached.
func qCustomerWorkflows(schema string, conds []string, n int) string {
	return fmt.Sprintf(`WITH docs AS (
 SELECT i.itemnum, RTRIM(i.itemname) AS title, RTRIM(d.itemtypename) AS doctype
 FROM %[1]s.itemdata i JOIN %[1]s.doctype d ON d.itemtypenum = i.itemtypenum
 WHERE i.status = 0 AND %[3]s)
SELECT TOP (%[4]d) docs.itemnum, docs.doctype, docs.title, RTRIM(l.lifecyclename) AS workflow,
 CASE WHEN MAX(CASE WHEN %[2]s THEN 1 ELSE 0 END) = 1 THEN 'open' ELSE 'left the workflow' END AS status,
 MAX(CASE WHEN %[2]s THEN RTRIM(s.statename) END) AS waiting_in,
 (SELECT TOP 1 RTRIM(s3.statename) FROM %[1]s.wflog w3 JOIN %[1]s.lcstate s3 ON s3.statenum = w3.statenum
   WHERE w3.itemnum = docs.itemnum AND w3.lcnum = w.lcnum ORDER BY w3.entrytime DESC) AS last_queue,
 MIN(w.entrytime) AS started, MAX(CASE WHEN %[2]s THEN w.entrytime ELSE w.exittime END) AS last_movement, COUNT(*) AS steps
FROM docs JOIN %[1]s.wflog w ON w.itemnum = docs.itemnum
JOIN %[1]s.lifecycle l ON l.lcnum = w.lcnum JOIN %[1]s.lcstate s ON s.statenum = w.statenum
GROUP BY docs.itemnum, docs.doctype, docs.title, l.lifecyclename, w.lcnum
ORDER BY last_movement DESC`, schema, stillOpen, strings.Join(conds, " AND "), n+1)
}

func documentWorkflow(ctx context.Context, q querier, c *config, itemnum int64, actions int) (string, error) {
	s, w := c.SQL.Schema, c.Grenzen.ZellenBreite
	var b strings.Builder
	cols, rows, more, err := q.query(ctx, qCurrent(s), []any{itemnum}, 50)
	if err != nil {
		return "", err
	}
	fmt.Fprintf(&b, "Document %d\n\nWhere Workflow holds it now (itemlc)\n", itemnum)
	if len(rows) == 0 {
		b.WriteString("(in no workflow queue by itemlc; open stays in the history below say where it waits)\n")
	} else {
		b.WriteString(table(cols, rows, more, w) + "\n")
	}
	cols, rows, more, err = q.query(ctx, qHistory(s), []any{itemnum}, c.Grenzen.ZeilenMax)
	if err != nil {
		return "", err
	}
	b.WriteString("\nHistory (each stay in a queue)\n")
	if len(rows) == 0 {
		b.WriteString("(the document never went through a workflow)")
	} else {
		b.WriteString(table(cols, rows, more, w))
	}
	if actions > 0 {
		cols, rows, more, err = q.query(ctx, qActions(s, actions), []any{itemnum}, actions)
		if err != nil {
			return "", err
		}
		b.WriteString("\n\nWorkflow log (newest first: actions, rules, tasks)\n")
		b.WriteString(table(cols, rows, more, w))
	}
	return b.String(), nil
}

// sinceDay: the day a status period starts (default: 90 days back).
func sinceDay(v string) (time.Time, error) {
	if strings.TrimSpace(v) == "" {
		t := time.Now().AddDate(0, 0, -90)
		return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local), nil
	}
	return parseDay(v)
}
