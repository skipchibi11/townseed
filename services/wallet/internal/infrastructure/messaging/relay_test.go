package messaging

import "testing"

func TestTopicFor(t *testing.T) {
	for eventType, want := range map[string]string{
		service + ".something_happened.v1": service + "-events",
		"other.something_requested.v1":     "other-commands",
	} {
		if got := topicFor(eventType); got != want {
			t.Errorf("%s goes to %s, want %s", eventType, got, want)
		}
	}
}
