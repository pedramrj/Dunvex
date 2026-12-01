package store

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
	stmt, err := tx.Prepare(`INSERT INTO isp_usage (day, asn, cc, inbound_id, via, who, bytes) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(day, asn, cc, inbound_id, via, who) DO UPDATE SET bytes = bytes + excluded.bytes`)
	if err != nil {
		tx.Rollback()
		return err
	}
	defer stmt.Close()
	for _, r := range rows {
		if _, err := stmt.Exec(r.Day, r.ASN, r.CC, r.Inbound, r.Via, r.Who, r.Bytes); err != nil {
			tx.Rollback()
			return err
		}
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
