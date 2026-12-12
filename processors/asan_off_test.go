//go:build !asan

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

// asanOn is false for an ordinary test build. See asan_on_test.go.
const asanOn = false
