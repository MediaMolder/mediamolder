//go:build asan

// Copyright (C) 2026 Thomas Vaughan
// SPDX-License-Identifier: LGPL-2.1-or-later

package processors

// asanOn is true when the tests are built with -asan. The go command
// sets the asan build tag for that build.
const asanOn = true
