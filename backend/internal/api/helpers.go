package api

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/google/uuid"
	"github.com/robfig/cron/v3"

	"soar/backend/internal/auth"
)

func actorName(r *http.Request) string {
	if claims, ok := authFromContext(r); ok {
		return claims.Name
	}
	return "system"
}

func actorRole(r *http.Request) string {
	if claims, ok := authFromContext(r); ok {
		return claims.Role
	}
	return ""
}

func actorUUIDOrNil(r *http.Request) *uuid.UUID {
	claims, ok := authFromContext(r)
	if !ok {
		return nil
	}
	return actorUUID(claims)
}

func uuidOrNull(s string) *uuid.UUID {
	if s == "" {
		return nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return &id
}

func jsonNewDecoder(r io.Reader) *json.Decoder {
	dec := json.NewDecoder(r)
	dec.DisallowUnknownFields()
	return dec
}

func cronParser() *cron.Parser {
	p := cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	return &p
}

// ensure auth import is used even if helpers change
var _ = auth.FromContext
