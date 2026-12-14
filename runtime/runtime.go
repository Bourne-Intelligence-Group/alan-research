// Package runtime exposes the existing single-host durable executor. These
// provisional aliases delegate to the same Store, reducer, runner and replay.
package runtime

import (
	"context"
	"github.com/JakeFAU/alan-research/effects"
	"github.com/JakeFAU/alan-research/internal/executor"
	"github.com/JakeFAU/alan-research/schema"
)

type Asset = effects.Asset
type AdapterAttempt = executor.AdapterAttempt
type AdapterResult = executor.AdapterResult
type Store = executor.Store
type Limits = executor.Limits
type Artifact = executor.Artifact
type Provision = executor.Provision
type Subject = executor.Subject
type InitialRun = executor.InitialRun
type Permission = executor.Permission
type RunID = executor.RunID
type Projection = executor.Projection
type RunState = executor.RunState
type Authority = executor.Authority
type DispatchAuthority = executor.DispatchAuthority
type Input = executor.Input
type AdmissionResult = executor.AdmissionResult
type RunOptions = executor.RunOptions
type RunReport = executor.RunReport
type Inspection = executor.Inspection
type ReplayReport = executor.ReplayReport
type ReceiptEvidence = executor.ReceiptEvidence
type ReleaseBasis = executor.ReleaseBasis
type UnknownRelease = executor.UnknownRelease
type ReleaseStatus = executor.ReleaseStatus
type PeerEvidence = executor.PeerEvidence
type PeerAdoption = executor.PeerAdoption
type PeerAdoptionStatus = executor.PeerAdoptionStatus
type InputFence = executor.InputFence
type TemplateBundle = executor.TemplateBundle
type TemplateAdmission = executor.TemplateAdmission
type BlockedReport = executor.BlockedReport
type BlockedRun = executor.BlockedRun
type ChainLink = executor.ChainLink
type Value = schema.Value

var ErrLimit = executor.ErrLimit
var ErrVersion = executor.ErrVersion
var ErrCorrupt = executor.ErrCorrupt
var ErrConflict = executor.ErrConflict
var ErrStale = executor.ErrStale
var ErrLocked = executor.ErrLocked

// ErrOwnershipLost means this store's owner lock file was unlinked or replaced
// while held, so another executor may also own the database. The Store refuses
// every later write and dispatch; close it.
var ErrOwnershipLost = executor.ErrOwnershipLost
var ErrRunActive = executor.ErrRunActive
var ErrDispatchMode = executor.ErrDispatchMode
var ErrDispatchAuthorityOpen = executor.ErrDispatchAuthorityOpen
var ErrReleaseRefused = executor.ErrReleaseRefused
var ErrAdoptionRefused = executor.ErrAdoptionRefused
var ErrAdoptionConflict = executor.ErrAdoptionConflict
var ErrInputFenced = executor.ErrInputFenced

// Peer answers (Store.FenceInput, Store.AdoptPeerAnswer).
const (
	PeerAdmitted     = executor.PeerAdmitted
	PeerRefused      = executor.PeerRefused
	PeerFenced       = executor.PeerFenced
	InputFenceTarget = executor.InputFenceTarget
)

func DefaultLimits() Limits { return executor.DefaultLimits() }
func Create(ctx context.Context, path string, p Provision, l Limits) (*Store, error) {
	return executor.Create(ctx, path, p, l)
}
func Open(ctx context.Context, path string, l Limits) (*Store, error) {
	return executor.Open(ctx, path, l)
}
func Inspect(ctx context.Context, path string, l Limits) (Inspection, error) {
	return executor.Inspect(ctx, path, l)
}
func Replay(ctx context.Context, path string, l Limits) (ReplayReport, error) {
	return executor.Replay(ctx, path, l)
}

// BlockedRuns reports the open runs that cannot progress without operator or
// host input (Phase 4G). It is read-only and sound: a reported run has no
// path on which it steps. It is complete for straight-line programs only.
func BlockedRuns(ctx context.Context, path string, l Limits) (BlockedReport, error) {
	return executor.BlockedRuns(ctx, path, l)
}

type CompositionProvision = executor.CompositionProvision
type ResourceRoot = executor.ResourceRoot
type ResourceLimits = executor.ResourceLimits

type InvocationAdmission = executor.InvocationAdmission
type InvocationDescriptor = executor.InvocationDescriptor
type InvocationOutcome = executor.InvocationOutcome
type InvocationFreeze = executor.InvocationFreeze
type InvocationPreparation = executor.InvocationPreparation

type RootCompletion = executor.RootCompletion

// InvocationHandoff fixes the two endpoints of a target identity exchange.
type InvocationHandoff = executor.InvocationHandoff

const HandoffPeer = executor.HandoffPeer

type ReconciliationProfile = executor.ReconciliationProfile
type ReceiptGrant = executor.ReceiptGrant
