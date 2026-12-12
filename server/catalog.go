package main

import (
	"database/sql"
	"errors"
	"net/http"
	"strings"

	"github.com/lib/pq"
)

func (s *server) catalogRoutes(handle func(string, string, func(http.ResponseWriter, request) error)) {
	const services = base + "/services"
	const service = services + "/{serviceId}"
	handle("GET "+services, "Viewer", s.services)
	handle("GET "+service+"/operations", "Viewer", s.serviceOperations)
	handle("GET "+base+"/credential-profiles", "Developer", s.listProfiles)
	handle("POST "+services, "Admin", s.addService)
	handle("POST "+service+"/operations", "Admin", s.addOperation)
	handle("POST "+service+"/imports", "Admin", s.importSpec)
	handle("GET "+base+"/grants", "Admin", s.grants)
	handle("POST "+base+"/grants", "Admin", s.grant)
	handle("DELETE "+base+"/grants/{grantId}", "Admin", s.revoke)
}

const operationJSON = `jsonb_strip_nulls(jsonb_build_object('id',id,'method','GET','path',path,'mode',mode,'credentialRef',nullif(credential_ref,'')))`

func (s *server) services(w http.ResponseWriter, r request) error {
	return s.list(w, r, `SELECT service AS id,name,coalesce(jsonb_agg(`+operationJSON+` ORDER BY id) FILTER(WHERE id IS NOT NULL),'[]') operations
 FROM catalog_visible WHERE consumer=$1 GROUP BY service,name,provider ORDER BY service,provider`, r.workspace)
}
func (s *server) serviceOperations(w http.ResponseWriter, r request) error {
	return s.list(w, r, `SELECT id,'GET' AS method,path,mode,nullif(credential_ref,'') AS "credentialRef",fields
 FROM catalog_visible WHERE consumer=$1 AND service=$2 AND id IS NOT NULL ORDER BY id`, r.workspace, r.PathValue("serviceId"))
}

func catalogError(err error) error {
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23505" {
		return fail(409)
	}
	return err
}

// Serialize local names and incoming shares in the consumer's namespace.
func lockCatalog(tx *sql.Tx, workspace string) error {
	return tx.QueryRow("SELECT id FROM workspaces WHERE id=$1 FOR NO KEY UPDATE", workspace).Scan(&workspace)
}

func (s *server) addService(w http.ResponseWriter, r request) error {
	var b struct{ ID, Name, Mode, Root, CredentialRef string }
	if err := r.decode(&b); err != nil {
		return err
	}
	if !catalogID.MatchString(b.ID) || strings.TrimSpace(b.Name) == "" || len(b.Name) > 200 {
		return invalid("service")
	}
	if _, err := s.destination(b.Mode, b.Root, b.CredentialRef); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockCatalog(tx, r.workspace); err != nil {
		return err
	}
	var id string
	err = tx.QueryRow(`INSERT INTO catalog_services SELECT $1,$2,$3,$4,$5,$6 WHERE NOT EXISTS
 (SELECT FROM catalog_visible WHERE consumer=$1 AND service=$2) RETURNING id`, r.workspace, b.ID, b.Name, b.Mode, b.Root, b.CredentialRef).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(409)
	}
	if err != nil {
		return catalogError(err)
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return reply(w, 201, object{"id": id, "name": b.Name, "operations": []operation{}})
}

func (s *server) grants(w http.ResponseWriter, r request) error {
	return s.list(w, r, `SELECT g.id,g.operation AS "operationId",g.consumer AS "workspaceId",g.status,
 g.created_at AS "createdAt",g.requested_at AS "requestedAt",
 (SELECT count(*) FROM catalog_dependencies WHERE grant_id=g.id) AS "dependentRevisions"
 FROM catalog_grants g WHERE provider=$1 ORDER BY created_at`, r.workspace)
}

func (s *server) grant(w http.ResponseWriter, r request) error {
	var b struct{ OperationID, WorkspaceID string }
	if err := r.decode(&b); err != nil {
		return err
	}
	if b.WorkspaceID == r.workspace || b.WorkspaceID == "" || !catalogID.MatchString(b.OperationID) {
		return invalid("grant")
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = lockCatalog(tx, b.WorkspaceID); err != nil {
		return err
	}
	var service, id string
	err = tx.QueryRow("SELECT service FROM catalog_operations WHERE workspace=$1 AND id=$2", r.workspace, b.OperationID).Scan(&service)
	if err != nil {
		return err
	}
	err = tx.QueryRow(`INSERT INTO catalog_grants(provider,operation,consumer,created_by)
 SELECT $1,$2,$3,$4 WHERE NOT EXISTS (SELECT FROM catalog_visible
 WHERE consumer=$3 AND (id=$2 OR (service=$5 AND provider<>$1))) RETURNING id`, r.workspace, b.OperationID, b.WorkspaceID, r.actor, service).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return fail(409)
	}
	if err != nil {
		return catalogError(err)
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return reply(w, 201, object{"id": id, "grantId": id, "status": "ACTIVE"})
}

func (s *server) revoke(w http.ResponseWriter, r request) error {
	id := r.PathValue("grantId")
	if !uuid.MatchString(id) {
		return fail(404)
	}
	tx, err := s.db.BeginTx(r.Context(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var status string
	err = tx.QueryRow("SELECT status FROM catalog_grants WHERE provider=$1 AND id=$2 FOR UPDATE", r.workspace, id).Scan(&status)
	if err != nil {
		return err
	}
	var n int
	if err = tx.QueryRow("SELECT count(*) FROM catalog_dependencies WHERE grant_id=$1", id).Scan(&n); err != nil {
		return err
	}
	if status == "ACTIVE" {
		status = "REVOKED"
		if n > 0 {
			status = "REVOKING"
		}
		_, err = tx.Exec("UPDATE catalog_grants SET status=$2,revoked_by=$3,requested_at=now() WHERE id=$1", id, status, r.actor)
		if err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	code := 200
	if status == "REVOKING" {
		code = 202
	}
	return reply(w, code, object{"grantId": id, "status": status, "dependentRevisions": n, "requiresVerification": status == "REVOKING"})
}
