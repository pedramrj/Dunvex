package store

import "time"

// Operator stats: what each operator's (ASN's) traffic rode on, by day,
// protocol (inbound) and path (straight, or through a relay). "who" is a user
// name for traffic the protocol servers saw. Kept for two weeks.

// ISPRow is one day's bytes of one user (or client) on one operator, protocol and path.
type ISPRow struct {
	Day     int64
	ASN     uint32
	CC      string
	Inbound int64
	Via     int64
	Who     string
	Bytes   int64
}

// AddISPUsage adds rows (bytes add up within a day).
func (s *Store) AddISPUsage(rows []ISPRow) error {
	if len(rows) == 0 {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	// a key that comes twice adds up: rows are summed before they go
	type key struct {
		day     int64
		asn     uint32
		cc      string
		inbound int64
		via     int64
		who     string
	}
	sum := map[key]int64{}
	var order []key
	for _, r := range rows {
		k := key{r.Day, r.ASN, r.CC, r.Inbound, r.Via, r.Who}
		if _, ok := sum[k]; !ok {
			order = append(order, k)
		}
		sum[k] += r.Bytes
	}
	list := make([][]any, 0, len(order))
	for _, k := range order {
		list = append(list, []any{k.day, int64(k.asn), k.cc, k.inbound, k.via, k.who, sum[k]})
	}
	if err := upsertRows(tx, `INSERT INTO isp_usage (day, asn, cc, inbound_id, via, who, bytes)`, list,
		`ON CONFLICT(day, asn, cc, inbound_id, via, who) DO UPDATE SET bytes = isp_usage.bytes + excluded.bytes`); err != nil {
		tx.Rollback()
		return err
	}
	if err := s.recordISP(tx, time.Now(), rows); err != nil { // the minute series
		tx.Rollback()
		return err
	}
	return tx.Commit()
}

// SetISPOrg remembers an operator's name and country.
func (s *Store) SetISPOrg(asn uint32, org, cc string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.DB.Exec(`INSERT INTO isp_orgs (asn, org, cc) VALUES (?, ?, ?)
		ON CONFLICT(asn) DO UPDATE SET org = excluded.org, cc = excluded.cc`, asn, org, cc)
	return err
}

// ISPOrgs returns every operator's name and country.
func (s *Store) ISPOrgs() (map[uint32][2]string, error) {
	rows, err := s.DB.Query(`SELECT asn, org, cc FROM isp_orgs`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uint32][2]string{}
	for rows.Next() {
		var asn uint32
		var org, cc string
		if err := rows.Scan(&asn, &org, &cc); err != nil {
			return nil, err
		}
		out[asn] = [2]string{org, cc}
	}
	return out, rows.Err()
}

// ISPDay is one day of one protocol and path on one operator (or country).
type ISPDay struct {
	Day     int64
	ASN     uint32
	CC      string
	Inbound int64
	Via     int64
	Who     int   // users (or clients) that day
	Bytes   int64 // all of them together
}

// ISPDays returns the days since `since`: for one operator (asn > 0), one
// country (asn 0, cc set), or every operator (both empty).
func (s *Store) ISPDays(asn uint32, cc string, since int64) ([]ISPDay, error) {
	q := `SELECT day, asn, cc, inbound_id, via, COUNT(DISTINCT who), SUM(bytes) FROM isp_usage WHERE day >= ?`
	args := []any{since}
	switch {
	case asn > 0:
		q += ` AND asn = ?`
		args = append(args, asn)
	case cc != "":
		q += ` AND cc = ?`
		args = append(args, cc)
	}
	q += ` GROUP BY day, asn, cc, inbound_id, via`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ISPDay
	for rows.Next() {
		var d ISPDay
		if err := rows.Scan(&d.Day, &d.ASN, &d.CC, &d.Inbound, &d.Via, &d.Who, &d.Bytes); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// ISPWho counts the distinct users (or clients) of each operator since `since`.
func (s *Store) ISPWho(since int64) (map[uint32]int, error) {
	rows, err := s.DB.Query(`SELECT asn, COUNT(DISTINCT who) FROM isp_usage WHERE day >= ? GROUP BY asn`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[uint32]int{}
	for rows.Next() {
		var asn uint32
		var n int
		if err := rows.Scan(&asn, &n); err != nil {
			return nil, err
		}
		out[asn] = n
	}
	return out, rows.Err()
}

// PruneISP drops the days before `before`.
func (s *Store) PruneISP(before int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, err := s.DB.Exec(`DELETE FROM isp_usage WHERE day < ?`, before)
	return err
}

// ISPBytesByCC is the bytes each protocol (inbound) carried for each country
// since day since: what a censor in that country saw of it.
func (s *Store) ISPBytesByCC(since int64) (map[int64]map[string]int64, error) {
	rows, err := s.DB.Query(`SELECT inbound_id, cc, SUM(bytes) FROM isp_usage WHERE day >= ? AND cc <> '' GROUP BY inbound_id, cc`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]map[string]int64{}
	for rows.Next() {
		var in, b int64
		var cc string
		if err := rows.Scan(&in, &cc, &b); err != nil {
			return nil, err
		}
		if out[in] == nil {
			out[in] = map[string]int64{}
		}
		out[in][cc] += b
	}
	return out, rows.Err()
}

// ISPUsersByCC is how many users (by name) the protocol servers saw from each
// country since day since.
func (s *Store) ISPUsersByCC(since int64) (map[string]int, error) {
	rows, err := s.DB.Query(`SELECT cc, COUNT(DISTINCT who) FROM isp_usage WHERE day >= ? AND cc <> '' AND who <> '' GROUP BY cc`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var cc string
		var n int
		if err := rows.Scan(&cc, &n); err != nil {
			return nil, err
		}
		out[cc] = n
	}
	return out, rows.Err()
}
