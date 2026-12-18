// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package gateway

import tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"

var (
	// ErrorVersionNotFound is returned when the deployment has no version of that number.
	ErrorVersionNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1013",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.version_not_found",
			DefaultValue: "Configuration version not found",
		},
	}
	// ErrorInvalidVersion is returned when a version is named by something other than a hash, a prefix
	// of at least seven of its characters, or "latest".
	ErrorInvalidVersion = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1014",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.invalid_version",
			DefaultValue: "A version is named by its hash, at least seven of its characters, or latest",
		},
	}
	// ErrorNoVersions is returned when something is to be applied before anything was captured.
	ErrorNoVersions = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1015",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.no_versions",
			DefaultValue: "No configuration version has been captured",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.no_versions.description",
			DefaultValue: "Capture a version of this deployment's configuration before applying one.",
		},
	}
	// ErrorAmbiguousVersion is returned when a prefix names more than one version.
	ErrorAmbiguousVersion = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1020",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.ambiguous_version",
			DefaultValue: "More than one version starts with that hash",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.ambiguous_version.description",
			DefaultValue: "Give more characters of the version's hash.",
		},
	}
	// ErrorNothingToRevert is returned when a gateway holds no earlier version to go back to.
	ErrorNothingToRevert = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1016",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.nothing_to_revert",
			DefaultValue: "This gateway holds no earlier version to revert to",
		},
	}
	// ErrorVersionRemoved is returned when the version being applied was removed by a capture. Found before
	// the import, when the version cannot be kept as it is, nothing was sent to the gateway. Found after it,
	// when the apply records it, the gateway received it, so applying a kept version records the gateway's
	// state again.
	ErrorVersionRemoved = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1018",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.version_removed",
			DefaultValue: "The version was removed while it was applied",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.version_removed.description",
			DefaultValue: "Only the newest versions are kept, and a capture removed this one. Apply a version " +
				"that is still kept.",
		},
	}
	// ErrorAppliedChanged is returned when another apply to the same gateway finished between this one
	// reading what the gateway held and recording what it now holds.
	ErrorAppliedChanged = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1019",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.applied_changed",
			DefaultValue: "Another apply to this gateway finished first",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.applied_changed.description",
			DefaultValue: "Check which version the gateway holds now, then apply again.",
		},
	}
	// ErrorMissingValues is returned when a version refers to variables or secrets the gateway does not
	// hold, naming them.
	ErrorMissingValues = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1017",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.missing_values",
			DefaultValue: "The gateway does not hold every value this version refers to",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.missing_values.description",
			DefaultValue: "The gateway lacks {{param(missing)}}. Set what is missing on the gateway, then apply again.",
		},
	}
	// ErrorMisplacedSecret is returned when the configuration being captured refers to a secret from a
	// field that holds no credential. A gateway would refuse the resource on import, and resolved
	// there the secret would be stored as an ordinary value.
	ErrorMisplacedSecret = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1026",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.misplaced_secret",
			DefaultValue: "A secret reference stands outside a credential field",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.misplaced_secret.description",
			DefaultValue: "A secret reference may only stand in a field that holds a credential",
		},
	}
	// ErrorApplyInProgress is returned when another apply or revert to the gateway was still running
	// after this one had waited as long as an import may take.
	ErrorApplyInProgress = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1029",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.apply_in_progress",
			DefaultValue: "Another apply to this gateway is still running",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.apply_in_progress.description",
			DefaultValue: "Wait for it to finish, then apply again.",
		},
	}
	// ErrorApplyTookTooLong is returned when an apply took longer to prepare than its lease allows for
	// an import, so it sent nothing rather than risk overlapping an apply that took the lease over.
	ErrorApplyTookTooLong = tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "GTW-5003",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.apply_took_too_long",
			DefaultValue: "The apply took too long to prepare and sent nothing to the gateway",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.apply_took_too_long.description",
			DefaultValue: "Reading the gateway's values or the version took too long. Apply again.",
		},
	}
	// ErrorRemovalsNeedConfirmation is returned when an apply would remove more resources from the
	// gateway than the deployment's threshold and was not confirmed.
	ErrorRemovalsNeedConfirmation = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1030",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.removals_need_confirmation",
			DefaultValue: "This apply would remove many resources from the gateway",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.removals_need_confirmation.description",
			DefaultValue: "Review the removals with a dry run, then apply again with confirmRemovals set " +
				"to go ahead.",
		},
	}
	// ErrorInvalidSelection is returned when an apply's selection names a resource the diff does not
	// report.
	ErrorInvalidSelection = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1025",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.invalid_selection",
			DefaultValue: "The selection names a resource this apply does not report",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.invalid_selection.description",
			DefaultValue: "Select changes by the keys a diff of this version reports for this gateway.",
		},
	}
	// ErrorGatewayPrivateAddress is returned when a call to a gateway was refused before it was made,
	// because its host resolves to a loopback, link-local or private address and the deployment does
	// not allow gateways on such addresses.
	ErrorGatewayPrivateAddress = tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "GTW-5002",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.gateway_private_address",
			DefaultValue: "The gateway's address resolves to a private address this deployment does not reach",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.gateway_private_address.description",
			DefaultValue: "The gateway's host resolves to a loopback, link-local or private address. Set " +
				"gateway.allow_private_addresses to reach gateways on such addresses, or register the gateway " +
				"on a public one.",
		},
	}
	// ErrorGatewayUnreachable is returned when a gateway could not be called or refused the import.
	ErrorGatewayUnreachable = tidcommon.ServiceError{
		Type: tidcommon.ServerErrorType,
		Code: "GTW-5001",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.gateway_unreachable",
			DefaultValue: "The gateway could not be reached, or refused the request",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.gateway_unreachable.description",
			DefaultValue: "Check that the gateway is running at its base URL, that it trusts this " +
				"control plane's key, and that its certificate verifies.",
		},
	}
	// ErrorResourceNotViewable names an applied resource whose type cannot be shown from a version.
	ErrorResourceNotViewable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1021",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.resource_not_viewable",
			DefaultValue: "This resource type cannot be shown from a version",
		},
	}
	// ErrorResourceNotReadable names an applied document that does not read as its resource: one
	// that is not YAML as it stands, as a document captured with template placeholders is not until its
	// values are filled in, or one its exporter cannot show.
	ErrorResourceNotReadable = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1022",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.resource_not_readable",
			DefaultValue: "The version's document cannot be read as a resource",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.resource_not_readable.description",
			DefaultValue: "A document captured with template placeholders, as a deployment that is not a " +
				"control plane captures it, is not YAML until its values are filled in.",
		},
	}
	// ErrorPromoteToItself is returned when a promotion names the same gateway as source and target.
	ErrorPromoteToItself = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1036",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.promote_to_itself",
			DefaultValue: "The source and target are the same gateway",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.promote_to_itself.description",
			DefaultValue: "Promote from one gateway to another.",
		},
	}
	// ErrorSourceRunsNothing is returned when a promotion's source gateway runs no version yet.
	ErrorSourceRunsNothing = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1037",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.source_runs_nothing",
			DefaultValue: "The source gateway runs no version yet",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.source_runs_nothing.description",
			DefaultValue: "Deploy a version to the source gateway before promoting it.",
		},
	}
	// ErrorDependencyNotDeployed is returned when a selection sent without its dependencies names a
	// resource that needs one the gateway does not hold as the version has it.
	ErrorDependencyNotDeployed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1032",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.dependency_not_deployed",
			DefaultValue: "A selected resource needs one the gateway does not hold",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.dependency_not_deployed.description",
			DefaultValue: "Select what the resource needs as well, or apply with withDependencies to send it " +
				"along.",
		},
	}
	// ErrorProjectNotFound is returned when a deploy is scoped to a project the deployment does not have.
	ErrorProjectNotFound = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1038",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.project_not_found",
			DefaultValue: "Project not found",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.project_not_found.description",
			DefaultValue: "Scope the deploy to a project of this deployment, by its id.",
		},
	}
	// ErrorSelectionOfOtherProject is returned when a deploy scoped to a project selects another
	// project's own resources, or a change that needs one of them the gateway lacks or refused.
	ErrorSelectionOfOtherProject = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1039",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.selection_of_other_project",
			DefaultValue: "The selection names or needs resources of other projects",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.selection_of_other_project.description",
			DefaultValue: "Another project's resources are deployed with that project. Leave them out.",
		},
	}
	// ErrorProjectNeedsLeftOut is returned when a deploy scoped to a project leaves out a resource the
	// project's selected resources need that the gateway lacks or refused.
	ErrorProjectNeedsLeftOut = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1040",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.project_needs_left_out",
			DefaultValue: "The selection leaves out what the project's resources need",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.project_needs_left_out.description",
			DefaultValue: "The selected resources need ones the gateway does not hold, or refused: " +
				"{{param(missing)}}. Select them as well, or leave out what needs them.",
		},
	}
	// ErrorRemovalInUse is returned when an apply would remove a resource that a document the gateway
	// keeps still names.
	ErrorRemovalInUse = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1033",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.removal_in_use",
			DefaultValue: "A resource to remove is still needed by one the gateway keeps",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.removal_in_use.description",
			DefaultValue: "Remove or update the resources that need it in the same apply, or leave it in place.",
		},
	}
	// ErrorPromotionIncomplete is returned when a promotion would leave the target with a resource
	// naming one it does not hold, because the source does not run the other as the version has it.
	ErrorPromotionIncomplete = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1042",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.promotion_incomplete",
			DefaultValue: "The source does not run what this promotion needs",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.promotion_incomplete.description",
			DefaultValue: "A promotion carries only what the source runs as the version has it. Deploy the " +
				"version to the source first.",
		},
	}
	// ErrorResourceNotDeployed names a resource no master of the gateway records.
	ErrorResourceNotDeployed = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1031",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.resource_not_deployed",
			DefaultValue: "No apply to this gateway has recorded the resource",
		},
	}
	// ErrorProjectNothingToRevert is a project's rollback on a gateway that no deploy of the project
	// can be rolled back from: none was scoped to it, its last was already rolled back, or the master
	// before it is no longer kept.
	ErrorProjectNothingToRevert = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1041",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.project_nothing_to_revert",
			DefaultValue: "The project has nothing on this gateway to roll back to",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.project_nothing_to_revert.description",
			DefaultValue: "A rollback returns the project's resources to what the gateway held before the " +
				"project's last deploy, once. Deploy the project to the gateway to roll it back again.",
		},
	}
	// ErrorOriginTooLong is returned when an apply names where its version came from with a label
	// longer than a master records.
	ErrorOriginTooLong = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1035",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.origin_too_long",
			DefaultValue: "The origin is too long",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.origin_too_long.description",
			DefaultValue: "Name where the version came from in at most 255 characters.",
		},
	}
	// ErrorDeployToSource is returned when a deploy names the default gateway while versions are captured
	// from it. A deploy would make what is authored there read only.
	ErrorDeployToSource = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1044",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.deploy_to_source",
			DefaultValue: "The default gateway is not deployed to",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.deploy_to_source.description",
			DefaultValue: "Versions are captured from the default gateway, where the configuration is authored. " +
				"Deploy them to another gateway.",
		},
	}
	// ErrorCaptureNamesSignIn is returned when a capture would carry a resource that names a resource
	// the default gateway signs operators in to the control plane with, which no other gateway has.
	ErrorCaptureNamesSignIn = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1045",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.capture_names_sign_in",
			DefaultValue: "The selection names a control plane sign-in resource",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.capture_names_sign_in.description",
			DefaultValue: "No other gateway has the resources operators sign in with, so leave out what names " +
				"them: {{param(places)}}",
		},
	}
	// ErrorNoSourceGateway is returned when a version is to be captured from the default gateway and none
	// is registered.
	ErrorNoSourceGateway = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1046",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.no_source_gateway",
			DefaultValue: "There is no default gateway to capture from",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.no_source_gateway.description",
			DefaultValue: "Register the gateway the configuration is authored on as the default gateway.",
		},
	}
	// ErrorSourceRefusedExport is returned when the default gateway refuses the export a version is
	// captured from.
	ErrorSourceRefusedExport = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1047",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.source_refused_export",
			DefaultValue: "The default gateway refused the export",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.source_refused_export.description",
			DefaultValue: "The default gateway answered {{param(reason)}}. Check that the gateway's key is " +
				"current and that it exports value references to the key.",
		},
	}
	// ErrorSourceRejectedSelection is returned when the default gateway answers a capture's export with a
	// client error other than a refusal of the key, such as a selection it cannot export.
	ErrorSourceRejectedSelection = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1050",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.source_rejected_selection",
			DefaultValue: "The default gateway did not accept the selection",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.source_rejected_selection.description",
			DefaultValue: "The default gateway answered {{param(reason)}}. Check the types and ids selected.",
		},
	}
	// ErrorNothingToCapture is returned when a capture holds no resource: the selection names nothing the
	// default gateway holds, or what it names is all left out of versions.
	ErrorNothingToCapture = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1049",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.nothing_to_capture",
			DefaultValue: "The capture holds no resources",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.nothing_to_capture.description",
			DefaultValue: "The selection names nothing the default gateway holds that a version may carry. " +
				"Check the types and ids selected.",
		},
	}
	// ErrorExportTooLarge is returned when the default gateway's export is larger than a version may hold.
	ErrorExportTooLarge = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1048",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.export_too_large",
			DefaultValue: "The configuration is larger than a version may hold",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.export_too_large.description",
			DefaultValue: "Select fewer resources to capture, such as leaving out users, then try again.",
		},
	}
	// ErrorDefaultGatewayRefused is returned when the default gateway refuses an export or an import a
	// control plane makes on its operator's behalf.
	ErrorDefaultGatewayRefused = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1051",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.default_gateway_refused",
			DefaultValue: "The default gateway refused the request",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key: "error.gatewayservice.default_gateway_refused.description",
			DefaultValue: "The default gateway answered {{param(reason)}}. Check that you may export and import " +
				"there, and what the request selects or carries.",
		},
	}
	// ErrorDefaultGatewayDeniedImport is returned when the default gateway denies the operator an import a
	// control plane makes on their behalf.
	ErrorDefaultGatewayDeniedImport = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1052",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.default_gateway_denied_import",
			DefaultValue: "The default gateway denied the import",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.default_gateway_denied_import.description",
			DefaultValue: "You do not have permission to import to the default gateway.",
		},
	}
	// ErrorDefaultGatewayDeniedList is returned when the default gateway denies the operator a list a
	// control plane reads on their behalf, such as of a project's resources before the project is deleted.
	ErrorDefaultGatewayDeniedList = tidcommon.ServiceError{
		Type: tidcommon.ClientErrorType,
		Code: "GTW-1053",
		Error: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.default_gateway_denied_list",
			DefaultValue: "The default gateway denied reading the project's resources",
		},
		ErrorDescription: tidcommon.I18nMessage{
			Key:          "error.gatewayservice.default_gateway_denied_list.description",
			DefaultValue: "You do not have permission to list the project's resources on the default gateway.",
		},
	}
)
