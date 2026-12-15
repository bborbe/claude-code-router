// Copyright (c) 2026 Benjamin Borbe All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package handler

import (
	"time"

	liblog "github.com/bborbe/log"
)

// NewRequestLogSampler returns the sampler that gates the router's
// per-request log lines ([req], [alias], [route]): at most one line per 10s
// at the V(2) production default, and every line at V(3) (developer debug)
// and above.
func NewRequestLogSampler() liblog.Sampler {
	return liblog.SamplerList{
		liblog.NewSampleTime(10 * time.Second),
		liblog.NewSamplerGlogLevel(3),
	}
}
