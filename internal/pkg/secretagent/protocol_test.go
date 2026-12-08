package secretagent

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEncodeAndDecodeRoundTrip(t *testing.T) {
	payload, err := EncodeRequest(`res"ource`, "key:with:colon")
	require.NoError(t, err)
	require.Equal(t, magic, binary.BigEndian.Uint32(payload[:4]))
	require.Contains(t, string(payload[8:]), `res\"ource`)
	require.Contains(t, string(payload[8:]), "key:with:colon")

	body := []byte(`{"SecretValue":"db-password\n"}`)
	frame := make([]byte, 8+len(body))
	binary.BigEndian.PutUint32(frame[:4], magic)
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(body)))
	copy(frame[8:], body)

	decoded, err := DecodeResponse(bytes.NewReader(frame))
	require.NoError(t, err)
	require.Equal(t, "db-password\n", string(decoded), "the value is returned exactly as sent")
}

func TestDecodeResponseKeepsValueAsIs(t *testing.T) {
	for _, value := range []string{
		"secret ",
		" secret",
		"secret\t",
		"secret\n",
		"secret\r\n",
		"line1\nline2\n",
		"  ",
	} {
		body, err := json.Marshal(response{SecretValue: value})
		require.NoError(t, err)

		decoded, err := DecodeResponse(bytes.NewReader(responseFrame(t, string(body))))
		require.NoError(t, err, "%q", value)
		require.Equal(t, value, string(decoded))
	}
}

func TestDecodeResponsePlaintext(t *testing.T) {
	decoded, err := DecodeResponse(bytes.NewReader(responseFrame(t, `{"SecretValue":"test"}`)))
	require.NoError(t, err)
	require.Equal(t, "test", string(decoded))
}

func TestDecodeResponseFailures(t *testing.T) {
	t.Run("agent error", func(t *testing.T) {
		frame := responseFrame(t, `{"Error":"resource not found","SecretValue":"c2VjcmV0"}`)
		_, err := DecodeResponse(bytes.NewReader(frame))
		require.EqualError(t, err, "resource not found")
		require.NotContains(t, err.Error(), "c2VjcmV0")
	})

	t.Run("invalid magic", func(t *testing.T) {
		frame := responseFrame(t, `{"SecretValue":"YQ=="}`)
		binary.BigEndian.PutUint32(frame[:4], 1)
		_, err := DecodeResponse(bytes.NewReader(frame))
		require.ErrorContains(t, err, "invalid header")
	})

	t.Run("too large", func(t *testing.T) {
		frame := make([]byte, 8)
		binary.BigEndian.PutUint32(frame[:4], magic)
		binary.BigEndian.PutUint32(frame[4:8], maxResponseBody+1)
		_, err := DecodeResponse(bytes.NewReader(frame))
		require.ErrorContains(t, err, "exceeds")
	})

	t.Run("empty secret", func(t *testing.T) {
		_, err := DecodeResponse(bytes.NewReader(responseFrame(t, `{"SecretValue":""}`)))
		require.ErrorContains(t, err, "empty secret")

		_, err = DecodeResponse(bytes.NewReader(responseFrame(t, `{}`)))
		require.ErrorContains(t, err, "empty secret")

		decoded, err := DecodeResponse(bytes.NewReader(responseFrame(t, `{"SecretValue":"****"}`)))
		require.NoError(t, err)
		require.Equal(t, "****", string(decoded))
	})

	t.Run("bad json", func(t *testing.T) {
		_, err := DecodeResponse(bytes.NewReader(responseFrame(t, `not-json`)))
		require.EqualError(t, err, "failed to decode secret agent response")
		require.NotContains(t, err.Error(), "not-json")
	})
}

func responseFrame(t *testing.T, body string) []byte {
	t.Helper()

	frame := make([]byte, 8+len(body))
	binary.BigEndian.PutUint32(frame[:4], magic)
	binary.BigEndian.PutUint32(frame[4:8], uint32(len(body)))
	copy(frame[8:], body)

	return frame
}

// TestEncodeRejectsOversizedRequest checks that a request too large to be a valid reference is refused before
// its payload is allocated.
func TestEncodeRejectsOversizedRequest(t *testing.T) {
	_, err := EncodeRequest("resource", strings.Repeat("k", maxRequestBody))
	require.ErrorContains(t, err, "exceeds")

	payload, err := EncodeRequest("resource", "key")
	require.NoError(t, err)
	require.NotEmpty(t, payload)
}
