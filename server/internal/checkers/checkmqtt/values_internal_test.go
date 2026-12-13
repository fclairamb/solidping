package checkmqtt

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func decode(t *testing.T, doc string) any {
	t.Helper()

	var data any
	require.NoError(t, json.Unmarshal([]byte(doc), &data))

	return data
}

func TestExtractValuesCapsMatchesPerPath(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	items := make([]string, 150)

	for i := range items {
		items[i] = "1"
	}

	values, truncated := extractValues([]string{"$[*]"}, decode(t, "["+strings.Join(items, ",")+"]"))

	r.True(truncated)
	r.Len(values["$[*]"], maxMatchesPerPath)
}

func TestExtractValuesBudget(t *testing.T) {
	t.Parallel()

	r := require.New(t)
	half := strings.Repeat("h", maxOutputMessage/2)
	// fill spends exactly what is left after $.a and two markers.
	fill := strings.Repeat("f", maxOutputMessage-(len(half)+2)-2*len(truncatedMarker)-2)
	data := decode(t, `{"a":"`+half+`","b":"`+half+`","c":1,"fill":"`+fill+
		`","big":"`+strings.Repeat("x", 2*maxOutputMessage)+`"}`)

	values, truncated := extractValues([]string{"$.a", "$.b", "$.big", "$.missing", "$[", "$.fill", "$.c"}, data)

	r.True(truncated)
	r.Equal(half, values["$.a"])
	r.Equal(truncatedMarker, values["$.b"], "a match larger than what is left")
	r.Equal(truncatedMarker, values["$.big"], "a match larger than the budget")
	r.Nil(values["$.missing"], "no match stays null")
	r.Nil(values["$["], "an invalid path records no match")
	r.Equal(fill, values["$.fill"])
	r.Equal(truncatedMarker, values["$.c"], "nothing collected once the budget is spent")
}

func TestJSONSizeWithin(t *testing.T) {
	t.Parallel()

	for _, doc := range []string{
		`{}`, `[]`, `null`, `true`, `-1.5e3`, `"é\"<>& "`,
		`{"a":[1,{"b":null,"c":"d"}],"e\n":{}}`, `[[],[{}],["x",2]]`,
	} {
		data := decode(t, doc)
		encoded, err := json.Marshal(data)
		require.NoError(t, err)

		size, ok := jsonSizeWithin(data, 1024)
		require.True(t, ok, doc)
		require.Equal(t, len(encoded), size, doc)

		_, ok = jsonSizeWithin(data, len(encoded)-1)
		require.False(t, ok, doc)
	}

	_, ok := jsonSizeWithin(map[string]any{strings.Repeat("k", 100): 1}, 50)
	require.False(t, ok, "a key over the limit")

	_, ok = jsonSizeWithin(map[string]any{"k": strings.Repeat("v", 100)}, 50)
	require.False(t, ok, "a map value over the limit")

	_, ok = jsonSizeWithin([]any{strings.Repeat("v", 100)}, 50)
	require.False(t, ok, "an array item over the limit")

	_, ok = jsonSizeWithin(make(chan int), 50)
	require.False(t, ok, "a value JSON cannot encode")
}
