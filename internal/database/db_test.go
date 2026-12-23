package database

import (
	"api.codepop.co.rs/internal/config"
	"testing"
)

func TestInvalidIdleTime(t *testing.T) {
	var c config.Config
	c.DB.MaxIdleTime = "invalid"
	if db, err := Open(c); err == nil || db != nil {
		t.Fatal("invalid pool setting accepted")
	}
}
