// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

//go:build !with_turbojpeg

package jpegenc

import "testing"

func TestEngine(t *testing.T) {
	if got := Engine(); got != EngineGo {
		t.Errorf("Engine() = %q, want %q", got, EngineGo)
	}
}
