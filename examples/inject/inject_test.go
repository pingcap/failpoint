// Copyright 2026 PingCAP, Inc.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package inject

import (
	"context"
	"testing"

	"github.com/pingcap/failpoint"
	"github.com/stretchr/testify/require"
)

func TestOff(t *testing.T) {
	const fpname = "github.com/pingcap/failpoint/examples/inject/test"
	ctx := failpoint.WithHook(context.Background(), func(context.Context, string) bool {
		return true
	})
	t.Cleanup(func() {
		require.NoError(t, failpoint.Disable(fpname))
	})
	tests := []struct {
		terms string
		want  bool
	}{
		{"return", true},
		{"off", false},
	}
	for _, tt := range tests {
		t.Run(tt.terms, func(t *testing.T) {
			require.NoError(t, failpoint.Enable(fpname, tt.terms))
			require.Equal(t, tt.want, inject())
			require.Equal(t, tt.want, injectContext(ctx))
		})
	}
}
