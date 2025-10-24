/*
 * Copyright 2025 Data Direct Networks
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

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
