//go:build !pdr_local

package localtestserver_test

import (
	"errors"
	"testing"
	"time"

	"github.com/philanton/pdr-test/internal/auth/localmail"
	"github.com/philanton/pdr-test/internal/localtestserver"
)

func TestNormalBuildRefusesEvenExplicitLocalSettings(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		endpoint, err := localtestserver.Open(t.Context(), localtestserver.Options{Enabled: enabled, Address: "127.0.0.1:0", Mailbox: localmail.New(time.Now)})
		if endpoint != nil || !errors.Is(err, localtestserver.ErrDisabled) {
			t.Fatal("normal build exposed local delivery")
		}
	}
}
