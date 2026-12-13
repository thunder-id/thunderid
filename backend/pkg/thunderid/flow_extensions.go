// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package thunderid

import (
	"github.com/thunder-id/thunderid/internal/flow/common"
	"github.com/thunder-id/thunderid/internal/flow/core"
)

// FlowInterceptor runs around flow steps, as registered with WithFlowInterceptor. It aliases ThunderID's
// internal type and can change between releases until it gets its own.
type FlowInterceptor = core.InterceptorInterface

// FlowInterceptorContext is what a FlowInterceptor receives. It aliases ThunderID's internal type.
type FlowInterceptorContext = core.InterceptorContext

// FlowInterceptorResponse is what a FlowInterceptor returns. It aliases ThunderID's internal type.
type FlowInterceptorResponse = common.InterceptorResponse
