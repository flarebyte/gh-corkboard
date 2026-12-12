package board

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
)

// AuditDashboardSnapshot contains one policy-consistent view for the dashboard.
type AuditDashboardSnapshot struct {
	Administrator string
	Topics        []string
	Agents        []string
	Documents     map[string]AuditDashboardDocument
	Audit         AuditLog
}

// AuditDashboardDocument contains public catalog fields for a live document.
type AuditDashboardDocument struct {
	ID, Name, Format, Scope, SchemaID, Status string
}

// ReadAuditDashboardSnapshot resolves the configured administrator and reads
// policy and audit history under one shared board lock.
func ReadAuditDashboardSnapshot(dir string) (AuditDashboardSnapshot, error) {
	var result AuditDashboardSnapshot
	var data []byte
	err := withLockedBoard(dir, false, func(root, index *os.Root) error {
		policy, err := loadAccess(index)
		if err != nil {
			return err
		}
		administrators := make([]string, 0)
		agents := make([]string, 0)
		for _, p := range policy.Principals {
			if p.effectiveRole() == "admin" {
				administrators = append(administrators, p.ID)
			}
			if kind, _, _ := principalParts(p.ID); kind == "agent" {
				agents = append(agents, p.ID)
			}
		}
		slices.Sort(administrators)
		if len(administrators) == 0 {
			return errors.New("access policy has no administrator")
		}
		result.Administrator = administrators[0]
		result.Topics = append([]string(nil), policy.Topics...)
		slices.Sort(result.Topics)
		result.Agents = agents
		slices.Sort(result.Agents)
		cat, err := loadCatalog(index, policy)
		if err != nil {
			return err
		}
		result.Documents = make(map[string]AuditDashboardDocument, len(cat.Documents))
		for _, doc := range cat.Documents {
			result.Documents[doc.ID] = AuditDashboardDocument{ID: doc.ID, Name: doc.Name, Format: doc.Format, Scope: doc.Scope, SchemaID: doc.SchemaID, Status: doc.Status}
		}
		file, err := openRegular(root, auditPath, os.O_RDONLY)
		if errors.Is(err, os.ErrNotExist) {
			data = []byte("changed_at,principal,action,id,name,format,schemaId,scope,status,previous_status,changed_fields,characters_changed\n")
			return nil
		}
		if err != nil {
			return fmt.Errorf("open %s: %w", auditPath, err)
		}
		data, err = io.ReadAll(file)
		return errors.Join(err, file.Close())
	})
	if err != nil {
		return AuditDashboardSnapshot{}, err
	}
	log, err := parseAuditLog(data)
	if err != nil {
		return AuditDashboardSnapshot{}, fmt.Errorf("%s: %w", auditPath, err)
	}
	result.Audit = log
	return result, nil
}
