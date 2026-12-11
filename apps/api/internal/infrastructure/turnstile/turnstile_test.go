package turnstile

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/bow/intraview/apps/api/internal/domain"
)

func TestVerify_FailClosedWithoutSecretOrToken(t *testing.T) {
	c := NewClient("", false, "", nil)
	err := c.Verify(context.Background(), "tok", "1.2.3.4")
	require.ErrorIs(t, err, domain.ErrTurnstileFailed)

	c2 := NewClient("secret", false, "", nil)
	err = c2.Verify(context.Background(), "", "1.2.3.4")
	require.ErrorIs(t, err, domain.ErrTurnstileFailed)
}

func TestVerify_TestModeBypasses(t *testing.T) {
	c := NewClient("", true, "", nil)
	require.NoError(t, c.Verify(context.Background(), "", ""))
}

func TestVerify_SiteverifySuccessAndFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.NoError(t, r.ParseForm())
		if r.FormValue("response") == "good" {
			_, _ = w.Write([]byte(`{"success":true}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":false}`))
	}))
	defer srv.Close()

	c := NewClient("secret", false, srv.URL, nil)
	require.NoError(t, c.Verify(context.Background(), "good", "1.2.3.4"))
	require.ErrorIs(t, c.Verify(context.Background(), "bad", "1.2.3.4"), domain.ErrTurnstileFailed)
}
