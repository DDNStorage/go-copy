package main

import (
	"testing"
)

func TestIsNotFoundError(t *testing.T) {
	tests := []struct {
		err      error
		expected bool
	}{
		{nil, false},
		{&mockError{"NotFound"}, true},
		{&mockError{"NoSuchKey"}, true},
		{&mockError{"404"}, true},
		{&mockError{"SomeOtherError"}, false},
	}

	for _, test := range tests {
		result := isNotFoundError(test.err)
		if result != test.expected {
			errMsg := "nil"
			if test.err != nil {
				errMsg = test.err.Error()
			}
			t.Errorf("isNotFoundError(%s) = %t, expected %t", errMsg, result, test.expected)
		}
	}
}

// mockError is a simple error implementation for testing
type mockError struct {
	message string
}

func (e *mockError) Error() string {
	return e.message
}
