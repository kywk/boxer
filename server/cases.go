package main

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

type mockReply struct {
	Status  int             `json:"status"`
	Body    json.RawMessage `json:"body,omitempty"`
	DelayMs int             `json:"delayMs,omitempty"`
}
type testCase struct {
	Name  string `json:"name"`
	Input struct {
		ID string `json:"id"`
	} `json:"input"`
	Mocks    map[string][]mockReply `json:"mocks"`
	Expected json.RawMessage        `json:"expected,omitempty"`
}

func (c testCase) validate() error {
	if strings.TrimSpace(c.Name) == "" || len(c.Name) > 200 {
		return invalid("name")
	}
	if !catalogID.MatchString(c.Input.ID) {
		return invalid("input.id")
	}
	if c.Mocks == nil || len(c.Mocks) > 30 {
		return invalid("mocks")
	}
	total := 0
	for id, seq := range c.Mocks {
		total += len(seq)
		if !safeID(id) || len(seq) == 0 || total > 90 {
			return invalid("mocks")
		}
		for _, m := range seq {
			if m.Status < 200 || m.Status > 599 || m.DelayMs < 0 || m.DelayMs > 10000 || m.Status < 300 && m.Status != 204 && m.Body == nil {
				return invalid("mocks." + id)
			}
		}
	}
	return nil
}

func (s *server) cases(w http.ResponseWriter, r request) error {
	id := r.PathValue("caseId")
	ctx := r.Context()
	args := []any{r.workspace, r.flow}
	if id == "" {
		var ok bool
		if err := s.db.QueryRowContext(ctx, "SELECT true FROM flows WHERE workspace=$1 AND id=$2", args...).Scan(&ok); err != nil {
			return err
		}
		if r.Method == "GET" {
			return s.list(w, r, `SELECT id AS "caseId",data->>'name' AS name FROM test_cases WHERE workspace=$1 AND flow=$2 ORDER BY name,id`, args...)
		}
	} else {
		args = append(args, id)
	}
	const filter = " WHERE workspace=$1 AND flow=$2 AND id=$3"
	const item = "data || jsonb_build_object('caseId',id)"
	query := "SELECT " + item + " FROM test_cases" + filter
	status := 200
	switch r.Method {
	case "POST", "PUT":
		var c testCase
		if err := r.decode(&c); err != nil {
			return err
		}
		if err := c.validate(); err != nil {
			return err
		}
		data, err := json.Marshal(c)
		if err != nil {
			return err
		}
		args = append(args, string(data), r.actor)
		if id == "" {
			status = 201
			query = "INSERT INTO test_cases(workspace,flow,data,editor) VALUES ($1,$2,$3,$4) RETURNING " + item
		} else {
			query = "UPDATE test_cases SET data=$4,editor=$5" + filter + " RETURNING " + item
		}
	case "DELETE":
		query = "DELETE FROM test_cases" + filter + " RETURNING json_build_object('caseId',id)"
	}
	var data json.RawMessage
	if err := s.db.QueryRowContext(ctx, query, args...).Scan(&data); err != nil {
		return err
	}
	return reply(w, status, data)
}

func (s *server) testFlow(w http.ResponseWriter, r request) error {
	var body struct {
		DraftVersion int64
		CaseID, Mode string
	}
	if err := r.decode(&body); err != nil {
		return err
	}
	if body.Mode != "" && body.Mode != "mock" {
		return invalid("mode")
	}
	if !uuid.MatchString(body.CaseID) {
		return invalid("caseId")
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var raw, data []byte
	err = tx.QueryRowContext(ctx, `SELECT f.draft,c.data FROM flows f JOIN test_cases c ON f.workspace=c.workspace AND f.id=c.flow
 WHERE f.workspace=$1 AND f.id=$2 AND c.id=$3`, r.workspace, r.flow, body.CaseID).Scan(&raw, &data)
	if err != nil {
		return err
	}
	var d draft
	var c testCase
	if err = json.Unmarshal(raw, &d); err != nil {
		return err
	}
	if err = json.Unmarshal(data, &c); err != nil {
		return err
	}
	if d.Version != body.DraftVersion {
		return fail(409)
	}
	if err = c.validate(); err != nil {
		return err
	}
	if err = s.expand(tx, r.workspace, r.flow, &d, &expansion{visiting: map[string]bool{}}); err != nil {
		return err
	}
	if _, _, err = s.compileExpanded(tx, r.workspace, r.flow, 1, d, nil); err != nil {
		return err
	}
	result, err := simulate(d, c)
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return fail(504)
	}
	return reply(w, 200, result)
}
