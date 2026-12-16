package auditstream_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/fclairamb/solidping/server/internal/auditstream"
	"github.com/fclairamb/solidping/server/internal/db/models"
	"github.com/fclairamb/solidping/server/internal/handlers/events"
)

// TestWireEventCarriesEveryEventResponseField: a field added to the GET
// /events item reaches the stream without touching this package.
func TestWireEventCarriesEveryEventResponseField(t *testing.T) {
	t.Parallel()

	wire := auditstream.WireEvent{Category: "member", Organization: auditstream.WireOrganization{UID: "o", Slug: "acme"}}
	responseType := reflect.TypeFor[events.EventResponse]()
	value := reflect.ValueOf(&wire.EventResponse).Elem()

	for i := range responseType.NumField() {
		field := value.Field(i)

		switch field.Kind() { //nolint:exhaustive // the kinds EventResponse uses
		case reflect.Pointer:
			field.Set(reflect.New(field.Type().Elem()))
		case reflect.String:
			field.SetString("x")
		case reflect.Map:
			field.Set(reflect.MakeMap(field.Type()))
			field.SetMapIndex(reflect.ValueOf("k"), reflect.ValueOf(any("v")))
		}
	}

	raw, err := json.Marshal(wire)
	require.NoError(t, err)

	var decoded map[string]any
	require.NoError(t, json.Unmarshal(raw, &decoded))

	for i := range responseType.NumField() {
		name, _, _ := strings.Cut(responseType.Field(i).Tag.Get("json"), ",")
		require.Contains(t, decoded, name, "EventResponse.%s is missing from the wire event", responseType.Field(i).Name)
	}

	require.Equal(t, "member", decoded["category"])
	require.Equal(t, map[string]any{"uid": "o", "slug": "acme"}, decoded["organization"])
	require.NotContains(t, decoded, "DeliveryID")
}

func TestNewTestEventIsRenderedWithTheCaller(t *testing.T) {
	t.Parallel()

	f := newFixture(t, []string{"member"})
	user := models.NewUser("alice@acme.com")
	user.Name = "alice"
	require.NoError(t, f.db.CreateUser(t.Context(), user))

	evt := auditstream.NewTestEvent(t.Context(), events.NewService(f.db), f.org, f.conn.UID, user.UID, time.Now())
	require.Equal(t, auditstream.TestEventType, evt.EventType)
	require.Equal(t, "integration", evt.Category)
	require.Equal(t, "alice", *evt.ActorName)
	require.Equal(t, f.conn.UID, evt.Payload["target_uid"])
	require.Equal(t, evt.UID, evt.ID())
}
