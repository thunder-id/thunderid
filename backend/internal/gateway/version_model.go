// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import (
	"encoding/json"
	"strings"
	"time"

	declarativeresource "github.com/thunder-id/thunderid/internal/system/declarative_resource"
)

// Version is a captured state of this deployment's configuration.
//
// A version is identified by a hash of what it captured, so the same configuration is always the same
// version, and it never changes once captured: applying one to a gateway is a deliberate choice and an
// earlier one stays available to apply again.
type Version struct {
	// Seq orders a deployment's versions, from 1, and is kept for retention and what a gateway holds. It
	// is shown as the version's number, which stays the same as older versions are removed; a version
	// is named by its hash.
	Seq int `json:"number"`
	// Hash is the SHA-256 of the captured configuration, in hex. A shorter prefix also names it.
	Hash string `json:"version"`
	// Name is what the version is called; Note says more about it.
	Name      string    `json:"name,omitempty"`
	Note      string    `json:"note,omitempty"`
	CreatedAt time.Time `json:"createdAt"`
	// CreatedBy is the user the version was captured for: who captured it, or whose change a capture
	// after a change followed. A current version replaced in place names the latest change's user.
	CreatedBy *Actor `json:"createdBy,omitempty"`
	// Resources is the exported configuration, one document per resource. A listing leaves it out.
	Resources string `json:"resources,omitempty"`
	// Skipped names the resources the export could not write, each with why, as an export reports
	// them. Only the capture's own answer carries it; it is not kept with the version.
	Skipped []declarativeresource.ExportError `json:"skipped,omitempty"`
	// Unchanged is set on a capture's answer when the configuration matched a version already captured,
	// which is answered instead of capturing the same configuration again.
	Unchanged bool `json:"unchanged,omitempty"`
	// References lists each place the version refers to a variable or a secret. Only a read of one
	// version carries it.
	References []ValueReference `json:"references,omitempty"`
	// Current marks the newest version when it was captured as the current one: a capture asked to
	// keep the configuration current replaces it until a gateway holds it. A listing sets it on the
	// newest version alone.
	Current bool `json:"current,omitempty"`
	// variables are the values the export carried beside the documents, sealed as one secret. A
	// reference-style export carries none. They are never returned by a read.
	variables string
}

// Kinds of value a reference names.
const (
	ReferenceVariable = "variable"
	ReferenceSecret   = "secret"
)

// ValueReference is one place a version refers to a variable or a secret by name: the resource that
// holds the reference and the field it stands in, so the value can be told apart by what it is for
// rather than by its name alone.
type ValueReference struct {
	Name         string `json:"name"`
	Kind         string `json:"kind"`
	ResourceType string `json:"resourceType"`
	ResourceID   string `json:"resourceId,omitempty"`
	// ResourceName is how the resource is known: its name, or a user's username.
	ResourceName string `json:"resourceName,omitempty"`
	// Field is the key the reference is the value of, or the list's key for a list item.
	Field string `json:"field,omitempty"`
	// List is set when the reference is a list's item: the value it names holds the list's items, as a
	// JSON list of strings or a single string.
	List bool `json:"list,omitempty"`
}

// key is the key of the resource the reference is in, as a diff reports it.
func (r ValueReference) key() string {
	return resourceKey(r.ResourceType, r.ResourceID, r.ResourceName)
}

// CaptureRequest is the body of a capture.
type CaptureRequest struct {
	Name string `json:"name,omitempty"`
	Note string `json:"note,omitempty"`
	// Current keeps the configuration as the current version rather than adding one: the newest
	// version is replaced when it was captured as current and no gateway holds it or could be
	// reverted to it. Once a gateway holds it, it stays, and the next such capture adds a new current
	// version. A console that captures on its own sets this, so it keeps one version up to date
	// rather than one for every change.
	Current bool `json:"current,omitempty"`
}

// AppliedVersion is what a gateway holds: the version last applied to it, and the one before, which
// is what a revert returns it to.
type AppliedVersion struct {
	GatewayID string `json:"gatewayId"`
	// AppliedVersion and PreviousVersion are the versions' places in order, 0 for none; Applied and
	// Previous are their hashes, which is how they are shown.
	AppliedVersion  int        `json:"-"`
	PreviousVersion int        `json:"-"`
	Applied         string     `json:"appliedVersion,omitempty"`
	Previous        string     `json:"previousVersion,omitempty"`
	AppliedAt       *time.Time `json:"appliedAt,omitempty"`
	// AppliedBy is the user who applied the version, or reverted the gateway to it.
	AppliedBy *Actor `json:"appliedBy,omitempty"`
	// Complete is false while the gateway holds the version only in part: the apply that recorded it
	// left changes out or had some refused, and the diff still offers the rest. ResourcesHeld of
	// ResourcesTotal count the version's resources the gateway's master holds as the version has them.
	// A later apply that brings the master level with the version records it complete. All three are
	// always given, so a version the gateway holds none of reads as 0 of its total.
	Complete       bool `json:"complete"`
	ResourcesHeld  int  `json:"resourcesHeld"`
	ResourcesTotal int  `json:"resourcesTotal"`
	// Master is the hash of the master the apply left; MasterSeq is its number, and PreviousMasterSeq
	// the number of the master a revert returns the gateway to, 0 for none.
	Master            string `json:"master,omitempty"`
	MasterSeq         int    `json:"-"`
	PreviousMasterSeq int    `json:"-"`
	// heldValues is when each value the version refers to was last set, as the gateway's store said
	// when it was applied, for the next apply to tell which were set again since.
	heldValues string
}

// appliedState is how far an apply took a gateway towards the version it records.
type appliedState struct {
	complete                     bool
	masterSeq, previousMasterSeq int
	master                       string
	held, total                  int
}

// ApplyRequest is the body of an apply. Version is a version's hash, a prefix of at least seven of its
// characters, or "latest", and defaults to "latest".
//
// Selection names, by key, the changes to send in this apply; the rest are neither written nor
// removed, and stay on offer for the next apply. Without a selection every change the diff reports
// is sent; an empty one sends nothing. Nothing about a selection is kept.
//
// WithDependencies, on by default, widens a selection to what the selected resources need that the
// gateway lacks or holds differently, so an application brings the flows and the unit it names.
// Off, a selection whose resource needs something the gateway lacks is refused.
type ApplyRequest struct {
	Version          string    `json:"version,omitempty"`
	DryRun           bool      `json:"dryRun,omitempty"`
	Selection        *[]string `json:"selection,omitempty"`
	WithDependencies *bool     `json:"withDependencies,omitempty"`
	// LeaveOut names changes to leave out of this apply and the applies after it, until one selects
	// them. Without a selection, an apply sends every change except those left out.
	LeaveOut []string `json:"leaveOut,omitempty"`
	// ConfirmRemovals lets the apply go ahead when it would remove more resources than the
	// deployment's threshold; without it such an apply is refused, so a rollback that would empty
	// a gateway is seen before it is sent.
	ConfirmRemovals bool `json:"confirmRemovals,omitempty"`
	// Origin is a label for where the version came from, recorded as given on each resource the
	// apply writes to the gateway's master. A caller promoting another environment's configuration
	// names that environment here.
	Origin string `json:"origin,omitempty"`
	// Project scopes the apply to one project, by its id. Without a selection it sends the project's own
	// changes and what they need that the gateway lacks or refused. A selection naming another
	// project's resources, or leaving out what the selected ones need that the gateway lacks, is
	// refused. The selection is not widened: WithDependencies is not read.
	Project string `json:"project,omitempty"`
	// Plan, when given, is the plan a preview reported (Diff.Plan). The apply is refused when the gateway
	// or the version no longer matches it, so removals confirmed from a preview are the ones sent.
	Plan string `json:"plan,omitempty"`
	// preview works the dry run out from the control plane's own records, without the gateway's import.
	preview bool
}

// PromoteRequest asks for the version one gateway runs to be applied to another, as a console promotes
// one stage to the next.
type PromoteRequest struct {
	SourceGatewayID string
	TargetGatewayID string
	DryRun          bool
	ConfirmRemovals bool
	// Project scopes the promotion as it scopes an apply, within what the source holds, and Selection
	// then names what to send in place of the project's defaults. Without a project, Selection is not
	// read.
	Project   string
	Selection *[]string
}

// RevertRequest is the body of a revert. Project, by its id, rolls back only that project's own
// resources, to what the gateway held before the last deploy scoped to it, and leaves every other
// resource as the gateway holds it now.
type RevertRequest struct {
	DryRun          bool   `json:"dryRun,omitempty"`
	ConfirmRemovals bool   `json:"confirmRemovals,omitempty"`
	Project         string `json:"project,omitempty"`
	// Plan, when given, is the plan a preview of the revert reported, as on an apply.
	Plan string `json:"plan,omitempty"`
	// preview works the dry run out from the control plane's own records, without the gateway's import.
	preview bool
}

// PreviewRequest asks what an apply of a version would do on a gateway, or with Revert what its revert
// would, as a dry run reports it but from the control plane's own records: the gateway's import is not
// asked, only its store, for which of the values the version refers to it holds. Project scopes either
// as it scopes an apply or a revert.
type PreviewRequest struct {
	Version string
	Project string
	Revert  bool
}

// RemovalCount is how many resources and sharing policies an apply sends the gateway to remove, against
// the deployment's threshold, above which the apply is refused until it is confirmed.
type RemovalCount struct {
	Count     int `json:"count"`
	Threshold int `json:"threshold"`
	// NeedsConfirmation is set when the count is above a threshold that is on.
	NeedsConfirmation bool `json:"needsConfirmation"`
}

// RemovalInUse is a removal the apply cannot send while a resource the gateway keeps still needs it: Key
// is the resource removed, by its key, and NeededBy the key of the resource that needs it.
type RemovalInUse struct {
	Key      string `json:"key"`
	NeededBy string `json:"neededBy"`
}

// ChangeKind says how a resource differs between what a gateway holds and what is applied to it.
type ChangeKind string

const (
	// ChangeAdded is a resource the gateway does not hold yet.
	ChangeAdded ChangeKind = "added"
	// ChangeUpdated is a resource the gateway holds in another form.
	ChangeUpdated ChangeKind = "updated"
	// ChangeDeleted is a resource the gateway holds that the applied version no longer has.
	ChangeDeleted ChangeKind = "deleted"
	// ChangeUnchanged is a resource the gateway already holds as it is.
	ChangeUnchanged ChangeKind = "unchanged"
)

// Change is one resource's difference between what the gateway's master records and the version.
// Key names the resource for a selection. Failed marks a resource the gateway refused on its last
// apply, which is offered again. Selected marks, on an apply's answer, a change the apply sent.
type Change struct {
	Key          string     `json:"key"`
	ResourceType string     `json:"resourceType"`
	ID           string     `json:"id,omitempty"`
	Name         string     `json:"name,omitempty"`
	Change       ChangeKind `json:"change"`
	Failed       bool       `json:"failed,omitempty"`
	Selected     bool       `json:"selected,omitempty"`
	// ValueChanged marks a resource offered as updated because a value it refers to was set on the
	// gateway again since the last apply, although its document did not change.
	ValueChanged bool `json:"valueChanged,omitempty"`
	// HeldBack marks a change an earlier apply left out for the applies after it. An apply without a
	// selection leaves it out again; one that selects it sends it and stops holding it back.
	HeldBack bool `json:"heldBack,omitempty"`
	// Needs lists the keys of the resources this one names by id in the version, which it needs on
	// the gateway to run. Required marks, on an apply's answer, a change sent because a selected
	// resource needs it, with RequiredBy the selected key.
	Needs      []string `json:"needs,omitempty"`
	Required   bool     `json:"required,omitempty"`
	RequiredBy string   `json:"requiredBy,omitempty"`
	// Replaces is, on an added change, the key of the removed resource of the same type and name that
	// it replaces. An apply sending the addition also sends that removal, ahead of the documents.
	Replaces string `json:"replaces,omitempty"`
	// Section places the change in a diff or an apply scoped to a project: the project's own resources
	// ("project"), what they need ("needed"), what belongs to no project ("shared"), or another
	// project's own ("other"). Required then marks a needed change the gateway lacks or refused, which
	// the project's resources cannot run without. UsedBy names, on a needed or shared change that
	// updates or removes what the gateway holds, the other projects whose resources there name it.
	Section string   `json:"section,omitempty"`
	UsedBy  []string `json:"usedBy,omitempty"`
	// Carried marks a shared change a project's deploy sends unless it is left out: a resource no
	// application names, such as the allowed origins or a translation, that the project's applications
	// still rely on.
	Carried bool `json:"carried,omitempty"`
	// Lines is the resource's document diffed line by line, from what the gateway holds to what is
	// applied. An unchanged resource has none.
	Lines []LineOp `json:"lines,omitempty"`
}

// LineOp is one line of a diff: Kind is " " for a line both sides have, "+" for one only the applied
// side has, and "-" for one only the held side has.
type LineOp struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// DiffSummary counts the changes by kind.
type DiffSummary struct {
	Added     int `json:"added"`
	Updated   int `json:"updated"`
	Deleted   int `json:"deleted"`
	Unchanged int `json:"unchanged"`
}

// Diff is how a version differs from what a gateway holds, as its master records it.
type Diff struct {
	// FromMaster is the hash of the gateway's master, and ToVersion the hash of the version.
	FromMaster string      `json:"fromMaster,omitempty"`
	ToVersion  string      `json:"toVersion"`
	Summary    DiffSummary `json:"summary"`
	Changes    []Change    `json:"changes"`
	// MisplacedSecrets are the places the version refers to a secret from a field that holds no
	// credential. A gateway refuses such a resource on import, so they are reported here first.
	MisplacedSecrets []ValueReference `json:"misplacedSecrets,omitempty"`
	// Missing, Changed, DroppedPolicies and Removals are reported only by a preview, as a dry run
	// reports the first three beside its diff: the values the gateway lacks that a change on offer refers
	// to, the values set on it since its version was applied, the sharing policies the apply would drop,
	// and how many removals the apply sends unless a selection says otherwise.
	Missing         *MissingValues  `json:"missing,omitempty"`
	Changed         *ChangedValues  `json:"changed,omitempty"`
	DroppedPolicies []DroppedPolicy `json:"droppedPolicies,omitempty"`
	Removals        *RemovalCount   `json:"removals,omitempty"`
	// RemovalsInUse, reported only by a preview, are the removals the apply cannot send as previewed,
	// each with what still needs it. The apply refuses them until what needs one goes along or is updated
	// in the same apply, or the removal is left out.
	RemovalsInUse []RemovalInUse `json:"removalsInUse,omitempty"`
	// Plan names what a preview was worked out from, for an apply or a revert to be bound to.
	Plan string `json:"plan,omitempty"`
}

// ApplyResult is what an apply or a revert reports.
type ApplyResult struct {
	GatewayID string `json:"gatewayId"`
	DryRun    bool   `json:"dryRun"`
	Diff      Diff   `json:"diff"`
	// Import is the gateway's own account of the import, passed through as it answered.
	Import json.RawMessage `json:"import,omitempty"`
	// PlainImport reports that the gateway has no managed import, so the apply went through its plain
	// import: what it wrote is not read only on that gateway until the gateway is upgraded.
	PlainImport bool `json:"plainImport,omitempty"`
	// Recorded reports whether the gateway's applied version moved, which every completed apply does
	// and a dry run never does. Import says which resources, if any, the gateway refused.
	Recorded bool `json:"recorded"`
	// Complete reports whether the gateway holds the recorded version whole after the apply; a
	// selection that left changes out, or a refusal, records it as partly applied. A dry run, which
	// records nothing, reports false.
	Complete bool `json:"complete"`
	// Master is the hash of the master the gateway holds after the apply, which records each resource
	// as the gateway accepted or refused it. A dry run writes none.
	Master string `json:"master,omitempty"`
	// Missing lists the values the version refers to that the gateway does not hold. Only a dry run
	// reports them: an apply that would leave one unset is refused instead.
	Missing *MissingValues `json:"missing,omitempty"`
	// Changed lists the values the version refers to that were set on the gateway after the version
	// it holds was applied, so a value that changed outside any version is seen before it takes
	// effect. Names only, never values.
	Changed *ChangedValues `json:"changed,omitempty"`
	// Queued reports that the latest version was not applied now, because another apply to the
	// gateway runs, and will be applied once that finishes. QueuedVersion is the version it will be.
	Queued        bool   `json:"queued,omitempty"`
	QueuedVersion string `json:"queuedVersion,omitempty"`
	// DroppedPolicies lists the sharing policies the version no longer carries for resources it sends again. The
	// gateway removes them, with the reshares its organization units issued beneath them where those lose their
	// standing, and they count toward the removals a deployment asks to be confirmed.
	DroppedPolicies []DroppedPolicy `json:"droppedPolicies,omitempty"`
}

// ChangedValues are the variables and secrets a version refers to whose values were set on a gateway
// after the version it holds was applied.
type ChangedValues struct {
	Variables []string `json:"variables,omitempty"`
	Secrets   []string `json:"secrets,omitempty"`
	// References says where the version refers to each changed value.
	References []ValueReference `json:"references,omitempty"`
}

// empty reports whether nothing changed.
func (c ChangedValues) empty() bool {
	return len(c.Variables) == 0 && len(c.Secrets) == 0
}

// MissingValues are the variables and secrets a version refers to that a gateway does not hold.
type MissingValues struct {
	Variables []string `json:"variables,omitempty"`
	Secrets   []string `json:"secrets,omitempty"`
	// References says where the version refers to each missing value.
	References []ValueReference `json:"references,omitempty"`
}

// empty reports whether nothing is missing.
func (m MissingValues) empty() bool {
	return len(m.Variables) == 0 && len(m.Secrets) == 0
}

// names lists the missing values by kind and name, as a refusal names them.
func (m MissingValues) names() string {
	names := make([]string, 0, len(m.Variables)+len(m.Secrets))
	for _, name := range m.Variables {
		names = append(names, ReferenceVariable+" "+name)
	}
	for _, name := range m.Secrets {
		names = append(names, ReferenceSecret+" "+name)
	}
	return strings.Join(names, "; ")
}
