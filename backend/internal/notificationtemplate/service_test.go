// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package notificationtemplate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"

	"github.com/thunder-id/thunderid/internal/system/config"
	serverconst "github.com/thunder-id/thunderid/internal/system/constants"
	"github.com/thunder-id/thunderid/internal/system/projectscope"
	"github.com/thunder-id/thunderid/internal/system/resourcedependency"
	"github.com/thunder-id/thunderid/internal/system/security"
	"github.com/thunder-id/thunderid/internal/system/sysauthz"
	"github.com/thunder-id/thunderid/internal/system/utils"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/tests/mocks/oumock"
	"github.com/thunder-id/thunderid/tests/mocks/resourcedependencymock"
	"github.com/thunder-id/thunderid/tests/mocks/sysauthzmock"
	"github.com/thunder-id/thunderid/tests/mocks/transactionmock"
)

// executingTransactioner returns a transaction mock that runs the operation inline, mirroring a
// committed transaction, so the store calls inside a transaction actually execute during tests.
func executingTransactioner(t interface {
	mock.TestingT
	Cleanup(func())
}) *transactionmock.TransactionerMock {
	m := transactionmock.NewTransactionerMock(t)
	m.EXPECT().Transact(mock.Anything, mock.Anything).RunAndReturn(
		func(ctx context.Context, txFunc func(context.Context) error) error {
			return txFunc(ctx)
		}).Maybe()
	return m
}

// allowAllAuthz returns an authorization mock that allows every action and every list, so tests not
// about authorization reach the logic they cover.
func allowAllAuthz(t interface {
	mock.TestingT
	Cleanup(func())
}) *sysauthzmock.SystemAuthorizationServiceInterfaceMock {
	m := sysauthzmock.NewSystemAuthorizationServiceInterfaceMock(t)
	m.On("IsActionAllowed", mock.Anything, mock.Anything, mock.Anything).Return(true, nil).Maybe()
	m.On("GetAccessibleResources", mock.Anything, mock.Anything, mock.Anything).
		Return(&sysauthz.AccessibleResources{AllAllowed: true}, nil).Maybe()
	return m
}

type NotificationTemplateServiceTestSuite struct {
	suite.Suite
	mockStore *notificationTemplateStoreInterfaceMock
	svc       NotificationTemplateServiceInterface
	ctx       context.Context
}

func TestNotificationTemplateServiceTestSuite(t *testing.T) {
	suite.Run(t, new(NotificationTemplateServiceTestSuite))
}

// initMutableTestRuntime initializes the server runtime in mutable mode (no store set, declarative
// resources off) so service calls that read it (e.g. isDeclarativeModeEnabled) work. Tests that need
// declarative mode re-initialize it themselves.
func initMutableTestRuntime(t interface {
	TempDir() string
	Fatalf(string, ...interface{})
}) {
	config.ResetServerRuntime()
	if err := config.InitializeServerRuntime(t.TempDir(), &config.Config{}); err != nil {
		t.Fatalf("init server runtime: %v", err)
	}
}

func (s *NotificationTemplateServiceTestSuite) SetupTest() {
	initMutableTestRuntime(s.T())
	s.mockStore = newNotificationTemplateStoreInterfaceMock(s.T())
	s.svc = newNotificationTemplateService(s.mockStore, executingTransactioner(s.T()), nil, allowAllAuthz(s.T()),
		nil, false,
		discardingBus{})
	s.ctx = context.Background()
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_Email() {
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "otp-verification").Return(false, nil)
	s.mockStore.On("CreateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.Handle == "otp-verification" && d.Content.Subject == "s.key" && d.Design != nil
	})).Return(nil)

	tmpl, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle:      "otp-verification",
		DisplayName: "OTP Verification",
		Content:     TemplateContent{Subject: "s.key", Body: "b.key"},
		Design:      &TemplateDesign{ColorScheme: colorSchemeLight},
	})
	s.Require().Nil(err)
	s.Require().NotEmpty(tmpl.ID)
	s.Require().Equal("otp-verification", tmpl.Handle)
	s.Require().Equal("OTP Verification", tmpl.DisplayName)
	s.Require().Equal("s.key", tmpl.Content.Subject)
	s.Require().NotNil(tmpl.Design)
	s.Require().Equal(colorSchemeLight, tmpl.Design.ColorScheme)
}

// TestCreateTemplate_KeepsProvidedID verifies an import's id is kept, so a template has the same id on
// every plane it is applied to.
func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_KeepsProvidedID() {
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "otp-verification").Return(false, nil)
	s.mockStore.On("CreateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.ID == "01900000-0000-7000-8000-0000000000a0"
	})).Return(nil)

	tmpl, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		ID:          "01900000-0000-7000-8000-0000000000a0",
		Handle:      "otp-verification",
		DisplayName: "OTP Verification",
		Content:     TemplateContent{Subject: "s.key", Body: "b.key"},
	})
	s.Require().Nil(err)
	s.Require().Equal("01900000-0000-7000-8000-0000000000a0", tmpl.ID)
}

// svcWithOU builds a service whose OU service is the given mock, so the create-path ouId validation is
// exercised (the shared SetupTest service has a nil OU service that skips the check).
func (s *NotificationTemplateServiceTestSuite) svcWithOU(
	ouMock *oumock.OrganizationUnitServiceInterfaceMock) NotificationTemplateServiceInterface {
	return newNotificationTemplateService(s.mockStore, executingTransactioner(s.T()), ouMock,
		allowAllAuthz(s.T()), nil, false,
		discardingBus{})
}

// TestCreateTemplate_StoresOU verifies a valid ouId is checked against the OU service and persisted on
// the DAO and echoed on the response.
func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_StoresOU() {
	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouMock.EXPECT().IsOrganizationUnitExists(mock.Anything, "ou-1").Return(true, nil)
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "otp-verification").Return(false, nil)
	s.mockStore.On("CreateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.OUID == "ou-1"
	})).Return(nil)

	tmpl, err := s.svcWithOU(ouMock).CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle:      "otp-verification",
		OUID:        "ou-1",
		DisplayName: "OTP Verification",
		Content:     TemplateContent{Subject: "s.key", Body: "b.key"},
	})
	s.Require().Nil(err)
	s.Require().Equal("ou-1", tmpl.OUID)
}

// TestCreateTemplate_MissingOU rejects a create with no ouId when an OU service is wired.
func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_MissingOU() {
	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())

	_, err := s.svcWithOU(ouMock).CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle:      "otp-verification",
		DisplayName: "OTP Verification",
		Content:     TemplateContent{Subject: "s.key", Body: "b.key"},
	})
	s.Require().NotNil(err)
	s.Require().Equal(ErrorInvalidOU.Code, err.Code)
}

// TestCreateTemplate_UnknownOU rejects a create whose ouId does not reference an existing OU.
func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_UnknownOU() {
	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouMock.EXPECT().IsOrganizationUnitExists(mock.Anything, "ghost").Return(false, nil)

	_, err := s.svcWithOU(ouMock).CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle:      "otp-verification",
		OUID:        "ghost",
		DisplayName: "OTP Verification",
		Content:     TemplateContent{Subject: "s.key", Body: "b.key"},
	})
	s.Require().NotNil(err)
	s.Require().Equal(ErrorInvalidOU.Code, err.Code)
}

// TestUpdateTemplate_OUImmutable confirms update preserves the stored ouId (it is not part of the
// update request) and echoes it on the response.
func (s *NotificationTemplateServiceTestSuite) TestUpdateTemplate_OUImmutable() {
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, "id-1").Return(templateDAO{
		ID: "id-1", Channel: ChannelTypeEmail, Handle: "otp-verification", OUID: "ou-1",
		Content: TemplateContent{Subject: "s", Body: "b"},
	}, nil)
	s.mockStore.On("UpdateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.OUID == "ou-1"
	})).Return(nil)

	tmpl, err := s.svc.UpdateTemplate(s.ctx, ChannelTypeEmail, "id-1", UpdateTemplateRequest{
		DisplayName: "OTP Verification",
		Content:     TemplateContent{Subject: "s.key", Body: "b.key"},
	})
	s.Require().Nil(err)
	s.Require().Equal("ou-1", tmpl.OUID)
}

// TestValidateTemplate_UnknownOU proves a dry run predicts the real apply's OU rejection: an invalid
// ouId fails ValidateTemplate just as it fails CreateTemplate.
func (s *NotificationTemplateServiceTestSuite) TestValidateTemplate_UnknownOU() {
	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouMock.EXPECT().IsOrganizationUnitExists(mock.Anything, "ghost").Return(false, nil)

	svcErr := s.svcWithOU(ouMock).ValidateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle:      "otp-verification",
		OUID:        "ghost",
		DisplayName: "OTP Verification",
		Content:     TemplateContent{Subject: "s.key", Body: "b.key"},
	})
	s.Require().NotNil(svcErr)
	s.Require().Equal(ErrorInvalidOU.Code, svcErr.Code)
}

// TestCreateTemplate_DeclarativeModeRejected verifies that in declarative-only mode a create is refused
// with the dedicated create-not-allowed error (NTM-1024), not the misleading read-only error, and
// without reaching the store.
func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_DeclarativeModeRejected() {
	config.ResetServerRuntime()
	s.Require().NoError(config.InitializeServerRuntime(s.T().TempDir(),
		&config.Config{DeclarativeResources: config.DeclarativeResources{Enabled: true}}))
	defer config.ResetServerRuntime()

	_, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle:      "new-handle",
		DisplayName: "New",
		Content:     TemplateContent{Subject: "s", Body: "b"},
	})
	s.Require().NotNil(err)
	s.Require().Equal(ErrorDeclarativeModeCreateNotAllowed.Code, err.Code)
}

// TestCreateTemplate_ContentRoundTrip stores realistic content for both channels and confirms the
// service maps the stored DAO back to the API shape verbatim (content is opaque at this layer).
func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_ContentRoundTrip() {
	const emailSubject = "{{t(notification.otp.email.subject)}}"
	const emailBody = "<p>{{t(notification.otp.email.message)}}</p><p>{{ctx(otp)}}</p>" +
		"<span style=\"color:{{design(palette.primary.main)}}\">{{ctx(expiryTime)}}</span>"
	const smsBody = "{{t(notification.otp.sms.message)}} {{ctx(otp)}}"

	s.mockStore.On("IsHandleExists", mock.Anything, mock.Anything, mock.Anything).Return(false, nil)
	// Assert the DAO handed to the store carries the content/design, so the test fails if create drops
	// it rather than passing on the GetTemplate mock's canned return alone.
	s.mockStore.On("CreateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.Channel == ChannelTypeEmail &&
			d.Content.Subject == emailSubject && d.Content.Body == emailBody &&
			d.Design != nil && d.Design.ColorScheme == colorSchemeDark
	})).Return(nil).Once()
	s.mockStore.On("CreateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.Channel == ChannelTypeSMS && d.Content.Body == smsBody &&
			d.Content.Subject == "" && d.Design == nil
	})).Return(nil).Once()
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, mock.Anything).Return(templateDAO{
		Channel: ChannelTypeEmail, Handle: "otp-verification",
		Content: TemplateContent{Subject: emailSubject, Body: emailBody},
		Design:  &TemplateDesign{ColorScheme: colorSchemeDark},
	}, nil)
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeSMS, mock.Anything).Return(templateDAO{
		Channel: ChannelTypeSMS, Handle: "otp-verification",
		Content: TemplateContent{Body: smsBody},
	}, nil)

	email, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle:      "otp-verification",
		DisplayName: "OTP Verification",
		Content:     TemplateContent{Subject: emailSubject, Body: emailBody},
		Design:      &TemplateDesign{ColorScheme: colorSchemeDark},
	})
	s.Require().Nil(err)

	gotEmail, err := s.svc.GetTemplate(s.ctx, ChannelTypeEmail, email.ID)
	s.Require().Nil(err)
	s.Require().Equal(emailSubject, gotEmail.Content.Subject)
	s.Require().Equal(emailBody, gotEmail.Content.Body)
	s.Require().NotNil(gotEmail.Design)
	s.Require().Equal(colorSchemeDark, gotEmail.Design.ColorScheme)

	sms, err := s.svc.CreateTemplate(s.ctx, ChannelTypeSMS, CreateTemplateRequest{
		Handle:      "otp-verification",
		DisplayName: "OTP Verification",
		Content:     TemplateContent{Body: smsBody},
	})
	s.Require().Nil(err)

	gotSMS, err := s.svc.GetTemplate(s.ctx, ChannelTypeSMS, sms.ID)
	s.Require().Nil(err)
	s.Require().Equal(smsBody, gotSMS.Content.Body)
	s.Require().Empty(gotSMS.Content.Subject)
	s.Require().Nil(gotSMS.Design)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_SMSPlainBodySucceeds() {
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeSMS, "otp-verification").Return(false, nil)
	s.mockStore.On("CreateTemplate", mock.Anything, mock.Anything).Return(nil)

	tmpl, err := s.svc.CreateTemplate(s.ctx, ChannelTypeSMS, CreateTemplateRequest{
		Handle:      "otp-verification",
		DisplayName: "OTP Verification",
		Content:     TemplateContent{Body: "b.key"},
	})
	s.Require().Nil(err)
	s.Require().Empty(tmpl.Content.Subject)
	s.Require().Nil(tmpl.Design)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_SMSRejectsEmailOnlyFields() {
	// Both rejections happen in channel validation, before any store call.
	_, err := s.svc.CreateTemplate(s.ctx, ChannelTypeSMS, CreateTemplateRequest{
		Handle: "otp", DisplayName: "OTP", Content: TemplateContent{Subject: "s.key", Body: "b.key"}})
	s.Require().Equal(ErrorSubjectNotAllowed.Code, err.Code)

	_, err = s.svc.CreateTemplate(s.ctx, ChannelTypeSMS, CreateTemplateRequest{
		Handle: "otp", DisplayName: "OTP", Content: TemplateContent{Body: "b.key"},
		Design: &TemplateDesign{ColorScheme: colorSchemeDark}})
	s.Require().Equal(ErrorDesignNotAllowed.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_DisplayNameTooLong() {
	_, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle:      "handle",
		DisplayName: strings.Repeat("a", maxDisplayNameLength+1),
		Content:     TemplateContent{Body: "b"},
	})
	s.Require().Equal(ErrorDisplayNameTooLong.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_DescriptionTooLong() {
	_, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle:      "handle",
		DisplayName: "OK",
		Description: strings.Repeat("d", maxDescriptionLength+1),
		Content:     TemplateContent{Body: "b"},
	})
	s.Require().Equal(ErrorDescriptionTooLong.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_HandleValidation() {
	// Missing handle.
	_, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		DisplayName: "n", Content: TemplateContent{Body: "b"}})
	s.Require().Equal(ErrorMissingHandle.Code, err.Code)

	// Not kebab-case (uppercase / spaces).
	_, err = s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "Not Valid", DisplayName: "n", Content: TemplateContent{Body: "b"}})
	s.Require().Equal(ErrorInvalidHandle.Code, err.Code)

	// Too long.
	_, err = s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: strings.Repeat("a", maxHandleLength+1), DisplayName: "n", Content: TemplateContent{Body: "b"}})
	s.Require().Equal(ErrorHandleTooLong.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_BlankFieldsRejected() {
	// A whitespace-only displayName is treated as missing.
	_, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "h", DisplayName: "   ", Content: TemplateContent{Body: "b"}})
	s.Require().Equal(ErrorMissingDisplayName.Code, err.Code)

	// A whitespace-only body is treated as missing.
	_, err = s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "h", DisplayName: "n", Content: TemplateContent{Body: "  \t\n "}})
	s.Require().Equal(ErrorMissingBody.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_Validation() {
	_, err := s.svc.CreateTemplate(s.ctx, "push", CreateTemplateRequest{
		Handle: "h", DisplayName: "n", Content: TemplateContent{Body: "b"}})
	s.Require().Equal(ErrorInvalidChannel.Code, err.Code)

	_, err = s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "h", Content: TemplateContent{Body: "b"}})
	s.Require().Equal(ErrorMissingDisplayName.Code, err.Code)

	_, err = s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{Handle: "h", DisplayName: "n"})
	s.Require().Equal(ErrorMissingBody.Code, err.Code)
}

// TestEmailSubjectRequired confirms an email template must carry a subject on both create and update,
// while SMS (which forbids a subject) is unaffected.
func (s *NotificationTemplateServiceTestSuite) TestEmailSubjectRequired() {
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "h").Return(false, nil)
	s.mockStore.On("CreateTemplate", mock.Anything, mock.Anything).Return(nil)

	// Create without a subject -> rejected (before store).
	_, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "h", DisplayName: "n", Content: TemplateContent{Body: "b"}})
	s.Require().Equal(ErrorMissingSubject.Code, err.Code)

	// A whitespace-only subject is treated as missing (before store).
	_, err = s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "h", DisplayName: "n", Content: TemplateContent{Subject: "  \t ", Body: "b"}})
	s.Require().Equal(ErrorMissingSubject.Code, err.Code)

	// With a subject it succeeds.
	created, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "h", DisplayName: "n", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().Nil(err)

	// Dropping the subject on update is likewise rejected (before store).
	_, err = s.svc.UpdateTemplate(s.ctx, ChannelTypeEmail, created.ID, UpdateTemplateRequest{
		DisplayName: "n", Content: TemplateContent{Body: "b"}})
	s.Require().Equal(ErrorMissingSubject.Code, err.Code)
}

// TestCreateTemplate_ConcurrentUniqueViolation simulates the race where the handle pre-check passes
// but the INSERT trips the DB UNIQUE constraint; the driver error must map to the 409 conflict.
func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_ConcurrentUniqueViolation() {
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "fresh").Return(false, nil)
	s.mockStore.On("CreateTemplate", mock.Anything, mock.Anything).Return(
		errors.New("pq: duplicate key value violates unique constraint " +
			"\"notification_template_deployment_id_channel_handle_key\""))

	_, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "fresh", DisplayName: "Fresh", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().NotNil(err)
	s.Require().Equal(ErrorTemplateHandleConflict.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestIsUniqueViolation() {
	s.Require().False(isUniqueViolation(nil))
	s.Require().False(isUniqueViolation(errors.New("some other error")))
	s.Require().True(isUniqueViolation(errors.New("UNIQUE constraint failed: NOTIFICATION_TEMPLATE.HANDLE")))
	s.Require().True(isUniqueViolation(fmt.Errorf("wrapped: %w",
		errors.New("pq: duplicate key value violates unique constraint"))))
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_HandleConflictPerChannel() {
	// Email create succeeds, the second email create with the same handle conflicts, and the same
	// handle on SMS is allowed (uniqueness is per channel).
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "dup").Return(false, nil).Once()
	s.mockStore.On("CreateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.Channel == ChannelTypeEmail
	})).Return(nil).Once()
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "dup").Return(true, nil).Once()
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeSMS, "dup").Return(false, nil).Once()
	s.mockStore.On("CreateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.Channel == ChannelTypeSMS
	})).Return(nil).Once()

	emailReq := CreateTemplateRequest{
		Handle: "dup", DisplayName: "Dup", Content: TemplateContent{Subject: "s", Body: "b"},
	}
	smsReq := CreateTemplateRequest{Handle: "dup", DisplayName: "Dup", Content: TemplateContent{Body: "b"}}

	_, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, emailReq)
	s.Require().Nil(err)

	_, err = s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, emailReq)
	s.Require().Equal(ErrorTemplateHandleConflict.Code, err.Code)

	_, err = s.svc.CreateTemplate(s.ctx, ChannelTypeSMS, smsReq)
	s.Require().Nil(err)
}

func (s *NotificationTemplateServiceTestSuite) TestUpdateTemplate() {
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "original").Return(false, nil).Once()
	s.mockStore.On("CreateTemplate", mock.Anything, mock.Anything).Return(nil).Once()

	created, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "original", DisplayName: "Original", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().Nil(err)

	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, created.ID).Return(templateDAO{
		ID: created.ID, Channel: ChannelTypeEmail, Handle: "original", DisplayName: "Original",
		Content: TemplateContent{Subject: "s", Body: "b"},
	}, nil).Once()
	s.mockStore.On("UpdateTemplate", mock.Anything, mock.Anything).Return(nil).Once()

	updated, err := s.svc.UpdateTemplate(s.ctx, ChannelTypeEmail, created.ID, UpdateTemplateRequest{
		DisplayName: "Renamed", Description: "desc", Content: TemplateContent{Subject: "s", Body: "b2"}})
	s.Require().Nil(err)
	// Handle is immutable and preserved on the response.
	s.Require().Equal("original", updated.Handle)
	s.Require().Equal("Renamed", updated.DisplayName)
	s.Require().Equal("desc", updated.Description)
	s.Require().Equal("b2", updated.Content.Body)

	// Updating a missing template -> not found.
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, "missing").
		Return(templateDAO{}, errTemplateNotFound).Once()
	_, err = s.svc.UpdateTemplate(s.ctx, ChannelTypeEmail, "missing", UpdateTemplateRequest{
		DisplayName: "x", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().Equal(ErrorTemplateNotFound.Code, err.Code)
}

// TestUpdateTemplate_DuplicateDisplayNameAllowed confirms display names are not unique; only handles
// are, and the handle cannot change on update.
func (s *NotificationTemplateServiceTestSuite) TestUpdateTemplate_DuplicateDisplayNameAllowed() {
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "a").Return(false, nil)
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "b").Return(false, nil)
	s.mockStore.On("CreateTemplate", mock.Anything, mock.Anything).Return(nil)

	_, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "a", DisplayName: "Shared", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().Nil(err)
	other, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "b", DisplayName: "Other", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().Nil(err)

	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, other.ID).Return(templateDAO{
		ID: other.ID, Channel: ChannelTypeEmail, Handle: "b", DisplayName: "Other",
		Content: TemplateContent{Subject: "s", Body: "b"},
	}, nil).Once()
	s.mockStore.On("UpdateTemplate", mock.Anything, mock.Anything).Return(nil).Once()

	updated, err := s.svc.UpdateTemplate(s.ctx, ChannelTypeEmail, other.ID, UpdateTemplateRequest{
		DisplayName: "Shared", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().Nil(err)
	s.Require().Equal("Shared", updated.DisplayName)
	s.Require().Equal("b", updated.Handle)
}

func (s *NotificationTemplateServiceTestSuite) TestGetAndList() {
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "a").Return(false, nil)
	s.mockStore.On("CreateTemplate", mock.Anything, mock.Anything).Return(nil)

	created, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "a", DisplayName: "A", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().Nil(err)

	createdDao := templateDAO{ID: created.ID, Channel: ChannelTypeEmail, Handle: "a", DisplayName: "A",
		Content: TemplateContent{Subject: "s", Body: "b"}}
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, created.ID).Return(createdDao, nil)
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, "missing").Return(templateDAO{}, errTemplateNotFound)
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeSMS, created.ID).Return(templateDAO{}, errTemplateNotFound)
	s.mockStore.On("CountTemplates", mock.Anything, ChannelTypeEmail).Return(1, nil)
	s.mockStore.On("ListTemplates", mock.Anything, ChannelTypeEmail, 30, 0).Return([]templateDAO{createdDao}, nil)

	got, err := s.svc.GetTemplate(s.ctx, ChannelTypeEmail, created.ID)
	s.Require().Nil(err)
	s.Require().Equal(created.ID, got.ID)
	s.Require().Equal("a", got.Handle)

	_, err = s.svc.GetTemplate(s.ctx, ChannelTypeEmail, "missing")
	s.Require().Equal(ErrorTemplateNotFound.Code, err.Code)

	// A template created for one channel is not visible under another.
	_, err = s.svc.GetTemplate(s.ctx, ChannelTypeSMS, created.ID)
	s.Require().Equal(ErrorTemplateNotFound.Code, err.Code)

	list, err := s.svc.ListTemplates(s.ctx, ChannelTypeEmail, 30, 0)
	s.Require().Nil(err)
	s.Require().Equal(1, list.TotalResults)
	s.Require().Equal(1, list.Count)
	s.Require().Equal(1, list.StartIndex)
	s.Require().Len(list.Templates, 1)
	s.Require().Equal(created.ID, list.Templates[0].ID)
	s.Require().Empty(list.Links)
}

func (s *NotificationTemplateServiceTestSuite) TestGetTemplateByHandle() {
	dao := templateDAO{ID: "id-1", Channel: ChannelTypeEmail, Handle: "a", DisplayName: "A",
		Content: TemplateContent{Subject: "s", Body: "b"}}
	s.mockStore.On("GetTemplateByHandle", mock.Anything, ChannelTypeEmail, "a").Return(dao, nil)
	s.mockStore.On("GetTemplateByHandle", mock.Anything, ChannelTypeEmail, "missing").
		Return(templateDAO{}, errTemplateNotFound)

	got, err := s.svc.GetTemplateByHandle(s.ctx, ChannelTypeEmail, "a")
	s.Require().Nil(err)
	s.Require().Equal("id-1", got.ID)
	s.Require().Equal("a", got.Handle)

	_, err = s.svc.GetTemplateByHandle(s.ctx, ChannelTypeEmail, "missing")
	s.Require().Equal(ErrorTemplateNotFound.Code, err.Code)

	// An empty handle is rejected before hitting the store.
	_, err = s.svc.GetTemplateByHandle(s.ctx, ChannelTypeEmail, "")
	s.Require().Equal(ErrorInvalidHandle.Code, err.Code)

	// An unsupported channel is rejected.
	_, err = s.svc.GetTemplateByHandle(s.ctx, ChannelType("push"), "a")
	s.Require().Equal(ErrorInvalidChannel.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestListTemplates_Pagination() {
	daos := []templateDAO{
		{ID: "a", Channel: ChannelTypeEmail, Handle: "a", DisplayName: "a", Content: TemplateContent{Body: "b"}},
		{ID: "b", Channel: ChannelTypeEmail, Handle: "b", DisplayName: "b", Content: TemplateContent{Body: "b"}},
		{ID: "c", Channel: ChannelTypeEmail, Handle: "c", DisplayName: "c", Content: TemplateContent{Body: "b"}},
	}
	s.mockStore.On("CountTemplates", mock.Anything, ChannelTypeEmail).Return(3, nil)
	s.mockStore.On("ListTemplates", mock.Anything, ChannelTypeEmail, 2, 0).Return(daos[:2], nil)
	s.mockStore.On("ListTemplates", mock.Anything, ChannelTypeEmail, 2, 2).Return(daos[2:], nil)

	// First page of two: total 3, count 2, a next link.
	page, err := s.svc.ListTemplates(s.ctx, ChannelTypeEmail, 2, 0)
	s.Require().Nil(err)
	s.Require().Equal(3, page.TotalResults)
	s.Require().Equal(2, page.Count)
	s.Require().Equal(1, page.StartIndex)
	s.Require().NotEmpty(page.Links)

	// Second page: remaining one.
	page, err = s.svc.ListTemplates(s.ctx, ChannelTypeEmail, 2, 2)
	s.Require().Nil(err)
	s.Require().Equal(1, page.Count)
	s.Require().Equal(3, page.StartIndex)
}

func (s *NotificationTemplateServiceTestSuite) TestListTemplates_InvalidPagination() {
	_, err := s.svc.ListTemplates(s.ctx, ChannelTypeEmail, 0, 0)
	s.Require().Equal(ErrorInvalidLimit.Code, err.Code)

	// Above the maximum page size (serverconst.MaxPageSize = 100) is rejected too.
	_, err = s.svc.ListTemplates(s.ctx, ChannelTypeEmail, 101, 0)
	s.Require().Equal(ErrorInvalidLimit.Code, err.Code)

	_, err = s.svc.ListTemplates(s.ctx, ChannelTypeEmail, 30, -1)
	s.Require().Equal(ErrorInvalidOffset.Code, err.Code)
}

// projectAwareSvc builds a service on a deployment that serves projects.
func (s *NotificationTemplateServiceTestSuite) projectAwareSvc() NotificationTemplateServiceInterface {
	return newNotificationTemplateService(s.mockStore, executingTransactioner(s.T()), nil, allowAllAuthz(s.T()),
		newProjectOUValidatorMock(s.T()), false, discardingBus{})
}

func (s *NotificationTemplateServiceTestSuite) TestListOrganizationTemplates_ExcludesProjectTemplates() {
	svc := s.projectAwareSvc()
	s.mockStore.On("CountTemplatesOutsideProjects", mock.Anything, ChannelTypeEmail).Return(3, nil)
	s.mockStore.On("ListTemplatesOutsideProjects", mock.Anything, ChannelTypeEmail, 2, 0).
		Return([]templateDAO{{ID: "a", Handle: "a"}, {ID: "b", Handle: "b"}}, nil)

	page, err := svc.ListOrganizationTemplates(s.ctx, ChannelTypeEmail, 2, 0, false)

	s.Require().Nil(err)
	s.Equal(3, page.TotalResults)
	s.Require().Len(page.Templates, 2)
	s.Require().NotEmpty(page.Links)
	for _, link := range page.Links {
		s.NotContains(link.Href, utils.QueryParamIncludeAll)
	}
	s.mockStore.AssertNotCalled(s.T(), "CountTemplates", mock.Anything, mock.Anything)
	s.mockStore.AssertNotCalled(s.T(), "ListTemplates", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
}

func (s *NotificationTemplateServiceTestSuite) TestListOrganizationTemplates_IncludeAllListsEveryTemplate() {
	svc := s.projectAwareSvc()
	s.mockStore.On("CountTemplates", mock.Anything, ChannelTypeEmail).Return(3, nil)
	s.mockStore.On("ListTemplates", mock.Anything, ChannelTypeEmail, 2, 0).
		Return([]templateDAO{{ID: "a", Handle: "a", ProjectID: testProjectID}, {ID: "b", Handle: "b"}}, nil)

	page, err := svc.ListOrganizationTemplates(s.ctx, ChannelTypeEmail, 2, 0, true)

	s.Require().Nil(err)
	s.Equal(3, page.TotalResults)
	s.Require().Len(page.Templates, 2)
	s.Equal(testProjectID, page.Templates[0].ProjectID)
	s.Require().NotEmpty(page.Links)
	for _, link := range page.Links {
		s.Contains(link.Href, "&includeAll=true")
	}
	s.mockStore.AssertNotCalled(s.T(), "CountTemplatesOutsideProjects", mock.Anything, mock.Anything)
}

// Where projects are required, every template is in one, so the organization list holds them all.
func (s *NotificationTemplateServiceTestSuite) TestListOrganizationTemplates_ProjectsRequiredListsEveryTemplate() {
	svc := newNotificationTemplateService(s.mockStore, executingTransactioner(s.T()), nil, allowAllAuthz(s.T()),
		newProjectOUValidatorMock(s.T()), true, discardingBus{})
	s.mockStore.On("CountTemplates", mock.Anything, ChannelTypeEmail).Return(1, nil)
	s.mockStore.On("ListTemplates", mock.Anything, ChannelTypeEmail, 10, 0).
		Return([]templateDAO{{ID: "a", Handle: "a", ProjectID: testProjectID}}, nil)

	page, err := svc.ListOrganizationTemplates(s.ctx, ChannelTypeEmail, 10, 0, false)

	s.Require().Nil(err)
	s.Require().Len(page.Templates, 1)
	s.mockStore.AssertNotCalled(s.T(), "CountTemplatesOutsideProjects", mock.Anything, mock.Anything)
}

// A deployment without a project validator also leaves project templates out unless includeAll is set.
func (s *NotificationTemplateServiceTestSuite) TestListOrganizationTemplates_WithoutProjectsExcludesProjectTemplates() {
	s.mockStore.On("CountTemplatesOutsideProjects", mock.Anything, ChannelTypeEmail).Return(1, nil)
	s.mockStore.On("ListTemplatesOutsideProjects", mock.Anything, ChannelTypeEmail, 10, 0).
		Return([]templateDAO{{ID: "b", Handle: "b"}}, nil)
	s.mockStore.On("CountTemplates", mock.Anything, ChannelTypeEmail).Return(2, nil)
	s.mockStore.On("ListTemplates", mock.Anything, ChannelTypeEmail, 10, 0).
		Return([]templateDAO{{ID: "a", Handle: "a", ProjectID: testProjectID}, {ID: "b", Handle: "b"}}, nil)

	page, err := s.svc.ListOrganizationTemplates(s.ctx, ChannelTypeEmail, 10, 0, false)

	s.Require().Nil(err)
	s.Require().Len(page.Templates, 1)
	s.Equal("b", page.Templates[0].ID)

	page, err = s.svc.ListOrganizationTemplates(s.ctx, ChannelTypeEmail, 10, 0, true)

	s.Require().Nil(err)
	s.Require().Len(page.Templates, 2)
}

func (s *NotificationTemplateServiceTestSuite) TestListOrganizationTemplates_StoreErrors() {
	cases := []struct {
		name     string
		setup    func()
		wantCode string
	}{
		{"count fails", func() {
			s.mockStore.On("CountTemplatesOutsideProjects", mock.Anything, ChannelTypeEmail).
				Return(0, errors.New("db"))
		}, tidcommon.InternalServerError.Code},
		{"count over composite limit", func() {
			s.mockStore.On("CountTemplatesOutsideProjects", mock.Anything, ChannelTypeEmail).
				Return(0, errResultLimitExceededInCompositeMode)
		}, ErrorResultLimitExceededInCompositeMode.Code},
		{"list fails", func() {
			s.mockStore.On("CountTemplatesOutsideProjects", mock.Anything, ChannelTypeEmail).Return(1, nil)
			s.mockStore.On("ListTemplatesOutsideProjects", mock.Anything, ChannelTypeEmail, 10, 0).
				Return(nil, errors.New("db"))
		}, tidcommon.InternalServerError.Code},
		{"list over composite limit", func() {
			s.mockStore.On("CountTemplatesOutsideProjects", mock.Anything, ChannelTypeEmail).Return(1, nil)
			s.mockStore.On("ListTemplatesOutsideProjects", mock.Anything, ChannelTypeEmail, 10, 0).
				Return(nil, errResultLimitExceededInCompositeMode)
		}, ErrorResultLimitExceededInCompositeMode.Code},
	}
	for _, tc := range cases {
		s.Run(tc.name, func() {
			s.SetupTest()
			svc := s.projectAwareSvc()
			tc.setup()

			page, err := svc.ListOrganizationTemplates(s.ctx, ChannelTypeEmail, 10, 0, false)

			s.Nil(page)
			s.Require().NotNil(err)
			s.Equal(tc.wantCode, err.Code)
		})
	}
}

func (s *NotificationTemplateServiceTestSuite) TestListTemplatesByOUID() {
	daos := []templateDAO{
		{ID: "a", Channel: ChannelTypeEmail, Handle: "a", OUID: "ou-1", DisplayName: "a"},
		{ID: "b", Channel: ChannelTypeEmail, Handle: "b", OUID: "ou-1", DisplayName: "b"},
	}
	s.mockStore.On("CountTemplatesByOUIDs", mock.Anything, ChannelTypeEmail, []string{"ou-1"}).Return(3, nil)
	s.mockStore.On("ListTemplatesByOUIDs", mock.Anything, ChannelTypeEmail, []string{"ou-1"}, 2, 0).Return(daos, nil)

	page, err := s.svc.ListTemplatesByOUID(s.ctx, ChannelTypeEmail, "ou-1", 2, 0)
	s.Require().Nil(err)
	s.Require().Equal(3, page.TotalResults)
	s.Require().Equal(2, page.Count)
	s.Require().Equal([]string{"a", "b"}, []string{page.Templates[0].ID, page.Templates[1].ID})
	s.Require().NotEmpty(page.Links)
	for _, link := range page.Links {
		s.Require().Contains(link.Href, "&filter=ouId+eq+%22ou-1%22")
	}
}

func (s *NotificationTemplateServiceTestSuite) TestListTemplatesByOUID_InvalidInput() {
	_, err := s.svc.ListTemplatesByOUID(s.ctx, ChannelTypeEmail, "", 10, 0)
	s.Require().Equal(ErrorInvalidOU.Code, err.Code)

	_, err = s.svc.ListTemplatesByOUID(s.ctx, ChannelType("push"), "ou-1", 10, 0)
	s.Require().Equal(ErrorInvalidChannel.Code, err.Code)

	_, err = s.svc.ListTemplatesByOUID(s.ctx, ChannelTypeEmail, "ou-1", 0, 0)
	s.Require().Equal(ErrorInvalidLimit.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestListTemplatesByOUID_StoreErrors() {
	testCases := []struct {
		name         string
		countErr     error
		listErr      error
		expectedCode string
	}{
		{name: "CountError", countErr: errors.New("db down"), expectedCode: tidcommon.InternalServerError.Code},
		{name: "CountLimitExceeded", countErr: errResultLimitExceededInCompositeMode,
			expectedCode: ErrorResultLimitExceededInCompositeMode.Code},
		{name: "ListError", listErr: errors.New("db down"), expectedCode: tidcommon.InternalServerError.Code},
		{name: "ListLimitExceeded", listErr: errResultLimitExceededInCompositeMode,
			expectedCode: ErrorResultLimitExceededInCompositeMode.Code},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			s.SetupTest()
			s.mockStore.On("CountTemplatesByOUIDs", mock.Anything, ChannelTypeEmail, []string{"ou-1"}).Return(2,
				tc.countErr)
			if tc.countErr == nil {
				s.mockStore.On("ListTemplatesByOUIDs", mock.Anything, ChannelTypeEmail, []string{"ou-1"}, 10, 0).
					Return(nil, tc.listErr)
			}

			_, err := s.svc.ListTemplatesByOUID(s.ctx, ChannelTypeEmail, "ou-1", 10, 0)
			s.Require().NotNil(err)
			s.Require().Equal(tc.expectedCode, err.Code)
		})
	}
}

func (s *NotificationTemplateServiceTestSuite) TestDeleteTemplate() {
	// Idempotent: deleting an absent template succeeds with no error (204).
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, "missing").
		Return(templateDAO{}, errTemplateNotFound).Once()
	s.Require().Nil(s.svc.DeleteTemplate(s.ctx, ChannelTypeEmail, "missing"))

	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "a").Return(false, nil).Once()
	s.mockStore.On("CreateTemplate", mock.Anything, mock.Anything).Return(nil).Once()
	created, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "a", DisplayName: "A", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().Nil(err)

	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, created.ID).Return(templateDAO{
		ID: created.ID, Channel: ChannelTypeEmail, Handle: "a"}, nil).Once()
	s.mockStore.On("DeleteTemplate", mock.Anything, ChannelTypeEmail, created.ID).Return(nil).Once()

	s.Require().Nil(s.svc.DeleteTemplate(s.ctx, ChannelTypeEmail, created.ID))
}

func (s *NotificationTemplateServiceTestSuite) TestDeleteTemplate_BlockedByFlowReference() {
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "a").Return(false, nil).Once()
	s.mockStore.On("CreateTemplate", mock.Anything, mock.Anything).Return(nil).Once()
	created, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "a", DisplayName: "A", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().Nil(err)

	total := 1
	reg := resourcedependencymock.NewRegistryMock(s.T())
	reg.EXPECT().GetDependencies(mock.Anything, mock.Anything, mock.Anything).Return(
		&resourcedependency.DependenciesResponse{
			TotalResults: &total,
			Usages: []resourcedependency.ResourceDependency{
				{BehaviorOnDelete: resourcedependency.BehaviorRestrict},
			},
		}, nil)
	s.svc.SetDependencyRegistry(reg)

	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, created.ID).Return(templateDAO{
		ID: created.ID, Channel: ChannelTypeEmail, Handle: "a"}, nil).Once()

	err = s.svc.DeleteTemplate(s.ctx, ChannelTypeEmail, created.ID)
	s.Require().Equal(ErrorTemplateInUse.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestDeleteTemplate_IncompleteDependencyResponse() {
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "a").Return(false, nil).Once()
	s.mockStore.On("CreateTemplate", mock.Anything, mock.Anything).Return(nil).Once()
	created, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "a", DisplayName: "A", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().Nil(err)

	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, created.ID).Return(templateDAO{
		ID: created.ID, Channel: ChannelTypeEmail, Handle: "a"}, nil)

	// A nil TotalResults means usage could not be determined; the delete must fail closed.
	emptyReg := resourcedependencymock.NewRegistryMock(s.T())
	emptyReg.EXPECT().GetDependencies(mock.Anything, mock.Anything, mock.Anything).Return(
		&resourcedependency.DependenciesResponse{}, nil).Once()
	s.svc.SetDependencyRegistry(emptyReg)
	delErr := s.svc.DeleteTemplate(s.ctx, ChannelTypeEmail, created.ID)
	s.Require().NotNil(delErr)
	s.Require().Equal(tidcommon.InternalServerError.Code, delErr.Code)

	// A nil response is likewise treated as a failure.
	nilReg := resourcedependencymock.NewRegistryMock(s.T())
	nilReg.EXPECT().GetDependencies(mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Once()
	s.svc.SetDependencyRegistry(nilReg)
	delErr = s.svc.DeleteTemplate(s.ctx, ChannelTypeEmail, created.ID)
	s.Require().NotNil(delErr)
	s.Require().Equal(tidcommon.InternalServerError.Code, delErr.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestUpdateTemplate_UnhappyPaths() {
	valid := UpdateTemplateRequest{DisplayName: "n", Content: TemplateContent{Body: "b"}}

	// Invalid channel and empty id are rejected before any store lookup.
	_, err := s.svc.UpdateTemplate(s.ctx, "push", "id", valid)
	s.Require().Equal(ErrorInvalidChannel.Code, err.Code)

	_, err = s.svc.UpdateTemplate(s.ctx, ChannelTypeEmail, "", valid)
	s.Require().Equal(ErrorInvalidTemplateID.Code, err.Code)

	// Field validation applies on update too, regardless of whether the template exists.
	_, err = s.svc.UpdateTemplate(s.ctx, ChannelTypeEmail, "id",
		UpdateTemplateRequest{Content: TemplateContent{Body: "b"}})
	s.Require().Equal(ErrorMissingDisplayName.Code, err.Code)

	_, err = s.svc.UpdateTemplate(s.ctx, ChannelTypeEmail, "id", UpdateTemplateRequest{DisplayName: "n"})
	s.Require().Equal(ErrorMissingBody.Code, err.Code)

	_, err = s.svc.UpdateTemplate(s.ctx, ChannelTypeSMS, "id", UpdateTemplateRequest{
		DisplayName: "n", Content: TemplateContent{Subject: "s", Body: "b"}})
	s.Require().Equal(ErrorSubjectNotAllowed.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestGetTemplate_UnhappyPaths() {
	_, err := s.svc.GetTemplate(s.ctx, "push", "id")
	s.Require().Equal(ErrorInvalidChannel.Code, err.Code)

	_, err = s.svc.GetTemplate(s.ctx, ChannelTypeEmail, "")
	s.Require().Equal(ErrorInvalidTemplateID.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestDeleteTemplate_UnhappyPaths() {
	err := s.svc.DeleteTemplate(s.ctx, "push", "id")
	s.Require().Equal(ErrorInvalidChannel.Code, err.Code)

	err = s.svc.DeleteTemplate(s.ctx, ChannelTypeEmail, "")
	s.Require().Equal(ErrorInvalidTemplateID.Code, err.Code)
}

// TestValidateTemplate_Valid verifies the dry-run validator accepts a well-formed request without
// touching the store.
func (s *NotificationTemplateServiceTestSuite) TestValidateTemplate_Valid() {
	svcErr := s.svc.ValidateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle:      "welcome",
		DisplayName: "Welcome",
		Content:     TemplateContent{Subject: "Hi", Body: "Hello"},
	})
	s.Require().Nil(svcErr)
}

// TestValidateTemplate_Rejections exercises the validator's channel, handle, and content checks. It
// mirrors CreateTemplate's validation without persisting, so no store calls are expected.
func (s *NotificationTemplateServiceTestSuite) TestValidateTemplate_Rejections() {
	// Unsupported channel.
	svcErr := s.svc.ValidateTemplate(s.ctx, "push", CreateTemplateRequest{
		Handle: "welcome", DisplayName: "W", Content: TemplateContent{Subject: "Hi", Body: "Hello"}})
	s.Require().Equal(ErrorInvalidChannel.Code, svcErr.Code)

	// Invalid handle.
	svcErr = s.svc.ValidateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "Invalid Handle", DisplayName: "W", Content: TemplateContent{Subject: "Hi", Body: "Hello"}})
	s.Require().Equal(ErrorInvalidHandle.Code, svcErr.Code)

	// Invalid content: an email with no subject.
	svcErr = s.svc.ValidateTemplate(s.ctx, ChannelTypeEmail, CreateTemplateRequest{
		Handle: "welcome", DisplayName: "W", Content: TemplateContent{Body: "Hello"}})
	s.Require().Equal(ErrorMissingSubject.Code, svcErr.Code)
}

// TestUpdateTemplate_ReadOnlyWhenDeclared verifies an update refused by the store for a declared
// template surfaces ErrorTemplateReadOnly.
func (s *NotificationTemplateServiceTestSuite) TestUpdateTemplate_ReadOnlyWhenDeclared() {
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, "declared-id").Return(templateDAO{
		ID: "declared-id", Channel: ChannelTypeEmail, Handle: "welcome", DisplayName: "Welcome",
		Content: TemplateContent{Subject: "s", Body: "b"},
	}, nil)
	s.mockStore.On("UpdateTemplate", mock.Anything, mock.Anything).Return(errDeclarativeTemplate)

	_, err := s.svc.UpdateTemplate(s.ctx, ChannelTypeEmail, "declared-id", UpdateTemplateRequest{
		DisplayName: "Renamed", Content: TemplateContent{Subject: "s", Body: "b2"}})
	s.Require().Equal(ErrorTemplateReadOnly.Code, err.Code)
}

// TestDeleteTemplate_ReadOnlyWhenDeclared verifies a delete refused by the store for a declared
// template surfaces ErrorTemplateReadOnly.
func (s *NotificationTemplateServiceTestSuite) TestDeleteTemplate_ReadOnlyWhenDeclared() {
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, "declared-id").Return(templateDAO{
		ID: "declared-id", Channel: ChannelTypeEmail, Handle: "welcome", DisplayName: "Welcome",
		Content: TemplateContent{Subject: "s", Body: "b"},
	}, nil)
	s.mockStore.On("DeleteTemplate", mock.Anything, ChannelTypeEmail, "declared-id").
		Return(errDeclarativeTemplate)

	err := s.svc.DeleteTemplate(s.ctx, ChannelTypeEmail, "declared-id")
	s.Require().Equal(ErrorTemplateReadOnly.Code, err.Code)
}

// TestDeleteTemplate_ReadOnlyTakesPrecedenceOverInUse verifies a declared template is refused as
// read-only (403) before the flow-dependency check, so a declared template a flow references does not
// return in-use (409). The dependency registry is therefore never consulted.
func (s *NotificationTemplateServiceTestSuite) TestDeleteTemplate_ReadOnlyTakesPrecedenceOverInUse() {
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, "declared-id").Return(templateDAO{
		ID: "declared-id", Channel: ChannelTypeEmail, Handle: "welcome", IsReadOnly: true}, nil)

	total := 1
	reg := resourcedependencymock.NewRegistryMock(s.T())
	reg.EXPECT().GetDependencies(mock.Anything, mock.Anything, mock.Anything).Return(
		&resourcedependency.DependenciesResponse{
			TotalResults: &total,
			Usages: []resourcedependency.ResourceDependency{
				{BehaviorOnDelete: resourcedependency.BehaviorRestrict},
			},
		}, nil).Maybe()
	s.svc.SetDependencyRegistry(reg)

	err := s.svc.DeleteTemplate(s.ctx, ChannelTypeEmail, "declared-id")
	s.Require().Equal(ErrorTemplateReadOnly.Code, err.Code)
}

// TestUpdateTemplate_ReadOnlyShortCircuits verifies an update on a declared template is refused as
// read-only before the store write is attempted (no UpdateTemplate call).
func (s *NotificationTemplateServiceTestSuite) TestUpdateTemplate_ReadOnlyShortCircuits() {
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, "declared-id").Return(templateDAO{
		ID: "declared-id", Channel: ChannelTypeEmail, Handle: "welcome", IsReadOnly: true,
		Content: TemplateContent{Subject: "s", Body: "b"}}, nil)

	_, err := s.svc.UpdateTemplate(s.ctx, ChannelTypeEmail, "declared-id", UpdateTemplateRequest{
		DisplayName: "Renamed", Content: TemplateContent{Subject: "s", Body: "b2"}})
	s.Require().Equal(ErrorTemplateReadOnly.Code, err.Code)
}

// --- resourcedependency.Provider: reserved system templates ---
// These verify that templates required by built-in notification endpoints are reported as blocking
// dependents through the service's resourcedependency.Provider implementation.

// otpDAO builds the reserved SMS OTP templateDAO with the given id.
func otpDAO(id string) templateDAO {
	return templateDAO{ID: id, Channel: ChannelTypeSMS, Handle: "otp",
		DisplayName: "OTP", Content: TemplateContent{Body: "{{ctx(otpCode)}}"}}
}

// TestBlocksReservedTemplate verifies the reserved OTP template is reported as a blocking dependency.
func (s *NotificationTemplateServiceTestSuite) TestBlocksReservedTemplate() {
	s.mockStore.On("GetTemplateByHandle", mock.Anything, ChannelTypeSMS, "otp").
		Return(otpDAO("otp-id"), nil).Once()

	usages, err := s.svc.GetResourceDependencies(
		s.ctx, resourcedependency.ResourceTypeNotificationTemplate, "otp-id")

	s.Require().NoError(err)
	s.Require().Len(usages, 1)
	s.Equal(resourcedependency.BehaviorRestrict, usages[0].BehaviorOnDelete)
	s.Equal("sms-otp-authentication", usages[0].ID)
	s.Len(resourcedependency.BlockingUsages(&resourcedependency.DependenciesResponse{Usages: usages}), 1)
}

// TestIgnoresUnrelatedTemplate verifies a different template id is not blocked by the OTP reservation.
func (s *NotificationTemplateServiceTestSuite) TestIgnoresUnrelatedTemplate() {
	s.mockStore.On("GetTemplateByHandle", mock.Anything, ChannelTypeSMS, "otp").
		Return(otpDAO("otp-id"), nil).Once()

	usages, err := s.svc.GetResourceDependencies(
		s.ctx, resourcedependency.ResourceTypeNotificationTemplate, "some-other-id")

	s.Require().NoError(err)
	s.Empty(usages)
}

// TestIgnoresOtherResourceTypes verifies the provider only reports for notification-template targets.
func (s *NotificationTemplateServiceTestSuite) TestIgnoresOtherResourceTypes() {
	usages, err := s.svc.GetResourceDependencies(s.ctx, resourcedependency.ResourceTypeFlow, "otp-id")

	s.Require().NoError(err)
	s.Empty(usages)
	s.mockStore.AssertNotCalled(s.T(), "GetTemplateByHandle")
}

// TestReservedTemplateNotProvisioned verifies an absent reserved template yields no dependency and no
// error, so an unrelated template can still be deleted before the OTP template is seeded.
func (s *NotificationTemplateServiceTestSuite) TestReservedTemplateNotProvisioned() {
	s.mockStore.On("GetTemplateByHandle", mock.Anything, ChannelTypeSMS, "otp").
		Return(templateDAO{}, errTemplateNotFound).Once()

	usages, err := s.svc.GetResourceDependencies(
		s.ctx, resourcedependency.ResourceTypeNotificationTemplate, "otp-id")

	s.Require().NoError(err)
	s.Empty(usages)
}

// TestStoreErrorSurfaced verifies a genuine store failure is returned, so the registry treats usage as
// unknown and the delete fails closed rather than removing a possibly-reserved template.
func (s *NotificationTemplateServiceTestSuite) TestStoreErrorSurfaced() {
	storeErr := errors.New("db down")
	s.mockStore.On("GetTemplateByHandle", mock.Anything, ChannelTypeSMS, "otp").
		Return(templateDAO{}, storeErr).Once()

	usages, err := s.svc.GetResourceDependencies(
		s.ctx, resourcedependency.ResourceTypeNotificationTemplate, "otp-id")

	s.Require().Error(err)
	s.Nil(usages)
}

func (s *NotificationTemplateServiceTestSuite) TestGetResourceDependencies_OUReportsTemplatesOfEveryChannel() {
	s.mockStore.On("ListTemplatesByOUIDs", mock.Anything, ChannelTypeEmail, []string{"ou-1"},
		serverconst.MaxCompositeStoreRecords, 0).
		Return([]templateDAO{{ID: "email-1", DisplayName: "Welcome"}}, nil).Once()
	s.mockStore.On("ListTemplatesByOUIDs", mock.Anything, ChannelTypeSMS, []string{"ou-1"},
		serverconst.MaxCompositeStoreRecords, 0).
		Return([]templateDAO{{ID: "sms-1", DisplayName: "OTP"}}, nil).Once()

	usages, err := s.svc.GetResourceDependencies(s.ctx, resourcedependency.ResourceTypeOU, "ou-1")

	s.Require().NoError(err)
	s.Equal([]resourcedependency.ResourceDependency{
		{
			ResourceType:     resourcedependency.ResourceTypeNotificationTemplate,
			ID:               "email-1",
			DisplayName:      "Welcome",
			BehaviorOnDelete: resourcedependency.BehaviorRestrict,
		},
		{
			ResourceType:     resourcedependency.ResourceTypeNotificationTemplate,
			ID:               "sms-1",
			DisplayName:      "OTP",
			BehaviorOnDelete: resourcedependency.BehaviorRestrict,
		},
	}, usages)
	s.mockStore.AssertNotCalled(s.T(), "GetTemplateByHandle", mock.Anything, mock.Anything, mock.Anything)
}

func (s *NotificationTemplateServiceTestSuite) TestGetResourceDependencies_OUWithoutTemplates() {
	s.mockStore.On("ListTemplatesByOUIDs", mock.Anything, ChannelTypeEmail, []string{"ou-1"},
		serverconst.MaxCompositeStoreRecords, 0).Return([]templateDAO{}, nil).Once()
	s.mockStore.On("ListTemplatesByOUIDs", mock.Anything, ChannelTypeSMS, []string{"ou-1"},
		serverconst.MaxCompositeStoreRecords, 0).Return([]templateDAO{}, nil).Once()

	usages, err := s.svc.GetResourceDependencies(s.ctx, resourcedependency.ResourceTypeOU, "ou-1")

	s.Require().NoError(err)
	s.NotNil(usages)
	s.Empty(usages)
}

func (s *NotificationTemplateServiceTestSuite) TestGetResourceDependencies_OUStoreError() {
	testCases := []struct {
		name  string
		setup func()
	}{
		{
			name: "EmailChannel",
			setup: func() {
				s.mockStore.On("ListTemplatesByOUIDs", mock.Anything, ChannelTypeEmail, []string{"ou-1"},
					serverconst.MaxCompositeStoreRecords, 0).Return(nil, errors.New("db down")).Once()
			},
		},
		{
			name: "SMSChannel",
			setup: func() {
				s.mockStore.On("ListTemplatesByOUIDs", mock.Anything, ChannelTypeEmail, []string{"ou-1"},
					serverconst.MaxCompositeStoreRecords, 0).
					Return([]templateDAO{{ID: "email-1", DisplayName: "Welcome"}}, nil).Once()
				s.mockStore.On("ListTemplatesByOUIDs", mock.Anything, ChannelTypeSMS, []string{"ou-1"},
					serverconst.MaxCompositeStoreRecords, 0).Return(nil, errors.New("db down")).Once()
			},
		},
	}

	for _, tc := range testCases {
		s.Run(tc.name, func() {
			s.SetupTest()
			tc.setup()

			usages, err := s.svc.GetResourceDependencies(s.ctx, resourcedependency.ResourceTypeOU, "ou-1")

			s.Require().EqualError(err, "db down")
			s.Nil(usages)
		})
	}
}

// testProjectID is the project the project tests place templates in.
const testProjectID = "proj-1"

// svcInProjects builds a service on a deployment that serves projects, with the given OU service and
// project validator mocks.
func (s *NotificationTemplateServiceTestSuite) svcInProjects(ouMock *oumock.OrganizationUnitServiceInterfaceMock,
	validator *projectOUValidatorMock) NotificationTemplateServiceInterface {
	return newNotificationTemplateService(s.mockStore, executingTransactioner(s.T()), ouMock, allowAllAuthz(s.T()),
		validator, true,
		discardingBus{})
}

func (s *NotificationTemplateServiceTestSuite) projectRequest(ouID string) CreateTemplateRequest {
	return CreateTemplateRequest{
		Handle:      "otp-verification",
		OUID:        ouID,
		ProjectID:   testProjectID,
		DisplayName: "OTP Verification",
		Content:     TemplateContent{Subject: "s.key", Body: "b.key"},
	}
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_InProjectWithoutOUUsesSystemOU() {
	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouMock.EXPECT().GetSystemOUID(mock.Anything).Return("sys-ou", nil)
	validator := newProjectOUValidatorMock(s.T())
	validator.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "sys-ou",
		security.ResourceTypeNotificationTemplate).Return(nil)
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "otp-verification").Return(false, nil)
	s.mockStore.On("CreateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.OUID == "sys-ou" && d.ProjectID == testProjectID
	})).Return(nil)

	tmpl, err := s.svcInProjects(ouMock, validator).CreateTemplate(s.ctx, ChannelTypeEmail, s.projectRequest(""))
	s.Require().Nil(err)
	s.Equal("sys-ou", tmpl.OUID)
	s.Equal(testProjectID, tmpl.ProjectID)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_InProjectRefusesAnOUOutsideIt() {
	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouMock.EXPECT().IsOrganizationUnitExists(mock.Anything, "ou-1").Return(true, nil)
	validator := newProjectOUValidatorMock(s.T())
	validator.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "ou-1",
		security.ResourceTypeNotificationTemplate).
		Return(&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: projectscope.OUNotInProjectErrorCode})

	_, err := s.svcInProjects(ouMock, validator).CreateTemplate(s.ctx, ChannelTypeEmail, s.projectRequest("ou-1"))
	s.Require().NotNil(err)
	s.Equal(ErrorOUNotInProject.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_RefusesAProjectThatDoesNotManageTemplates() {
	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouMock.EXPECT().IsOrganizationUnitExists(mock.Anything, "ou-1").Return(true, nil)
	validator := newProjectOUValidatorMock(s.T())
	validator.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "ou-1",
		security.ResourceTypeNotificationTemplate).
		Return(&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: projectscope.TypeNotManagedErrorCode})

	_, err := s.svcInProjects(ouMock, validator).CreateTemplate(s.ctx, ChannelTypeEmail, s.projectRequest("ou-1"))
	s.Require().NotNil(err)
	s.Equal(projectscope.TypeNotManagedErrorCode, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_RefusesAProjectThatDoesNotExist() {
	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouMock.EXPECT().GetSystemOUID(mock.Anything).Return("sys-ou", nil)
	validator := newProjectOUValidatorMock(s.T())
	validator.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "sys-ou",
		security.ResourceTypeNotificationTemplate).
		Return(&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: projectscope.ProjectNotFoundErrorCode})

	_, err := s.svcInProjects(ouMock, validator).CreateTemplate(s.ctx, ChannelTypeEmail, s.projectRequest(""))
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidProject.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_FailsWhenTheProjectCannotBeChecked() {
	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouMock.EXPECT().GetSystemOUID(mock.Anything).Return("sys-ou", nil)
	validator := newProjectOUValidatorMock(s.T())
	validator.EXPECT().ValidateProjectOU(mock.Anything, testProjectID, "sys-ou",
		security.ResourceTypeNotificationTemplate).Return(&tidcommon.InternalServerError)

	_, err := s.svcInProjects(ouMock, validator).CreateTemplate(s.ctx, ChannelTypeEmail, s.projectRequest(""))
	s.Require().NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_FailsWhenTheSystemOUCannotBeRead() {
	ouMock := oumock.NewOrganizationUnitServiceInterfaceMock(s.T())
	ouMock.EXPECT().GetSystemOUID(mock.Anything).Return("", &tidcommon.InternalServerError)
	validator := newProjectOUValidatorMock(s.T())

	_, err := s.svcInProjects(ouMock, validator).CreateTemplate(s.ctx, ChannelTypeEmail, s.projectRequest(""))
	s.Require().NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_RequiresAProjectWhereProjectsAreServed() {
	validator := newProjectOUValidatorMock(s.T())
	request := s.projectRequest("ou-1")
	request.ProjectID = ""

	_, err := s.svcInProjects(nil, validator).CreateTemplate(s.ctx, ChannelTypeEmail, request)
	s.Require().NotNil(err)
	s.Equal(ErrorProjectRequired.Code, err.Code)

	err = s.svcInProjects(nil, validator).ValidateTemplate(s.ctx, ChannelTypeEmail, request)
	s.Require().NotNil(err)
	s.Equal(ErrorProjectRequired.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_KeepsTheProjectUncheckedWithoutProjects() {
	s.mockStore.On("IsHandleExists", mock.Anything, ChannelTypeEmail, "otp-verification").Return(false, nil)
	s.mockStore.On("CreateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.ProjectID == testProjectID
	})).Return(nil)

	tmpl, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, s.projectRequest(""))
	s.Require().Nil(err)
	s.Equal(testProjectID, tmpl.ProjectID)
}

func (s *NotificationTemplateServiceTestSuite) storedTemplate() templateDAO {
	return templateDAO{ID: "id-1", Channel: ChannelTypeEmail, Handle: "otp", OUID: "sys-ou",
		ProjectID: testProjectID, DisplayName: "OTP", Content: TemplateContent{Subject: "s", Body: "b"}}
}

func (s *NotificationTemplateServiceTestSuite) updateRequest(projectID string) UpdateTemplateRequest {
	return UpdateTemplateRequest{ProjectID: projectID, DisplayName: "OTP 2",
		Content: TemplateContent{Subject: "s", Body: "b"}}
}

func (s *NotificationTemplateServiceTestSuite) TestUpdateTemplate_KeepsItsProjectWithoutOne() {
	validator := newProjectOUValidatorMock(s.T())
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, "id-1").Return(s.storedTemplate(), nil)
	s.mockStore.On("UpdateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.ProjectID == testProjectID
	})).Return(nil)

	tmpl, err := s.svcInProjects(nil, validator).UpdateTemplate(s.ctx, ChannelTypeEmail, "id-1", s.updateRequest(""))
	s.Require().Nil(err)
	s.Equal(testProjectID, tmpl.ProjectID)
}

func (s *NotificationTemplateServiceTestSuite) TestUpdateTemplate_MovesToAnotherProject() {
	validator := newProjectOUValidatorMock(s.T())
	validator.EXPECT().ValidateProjectOU(mock.Anything, "proj-2", "sys-ou",
		security.ResourceTypeNotificationTemplate).Return(nil)
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, "id-1").Return(s.storedTemplate(), nil)
	s.mockStore.On("UpdateTemplate", mock.Anything, mock.MatchedBy(func(d templateDAO) bool {
		return d.ProjectID == "proj-2"
	})).Return(nil)

	tmpl, err := s.svcInProjects(nil, validator).UpdateTemplate(s.ctx, ChannelTypeEmail, "id-1",
		s.updateRequest("proj-2"))
	s.Require().Nil(err)
	s.Equal("proj-2", tmpl.ProjectID)
}

func (s *NotificationTemplateServiceTestSuite) TestUpdateTemplate_RefusesAProjectThatDoesNotExist() {
	validator := newProjectOUValidatorMock(s.T())
	validator.EXPECT().ValidateProjectOU(mock.Anything, "proj-2", "sys-ou", security.ResourceTypeNotificationTemplate).
		Return(&tidcommon.ServiceError{Type: tidcommon.ClientErrorType, Code: projectscope.ProjectNotFoundErrorCode})
	s.mockStore.On("GetTemplate", mock.Anything, ChannelTypeEmail, "id-1").Return(s.storedTemplate(), nil)

	_, err := s.svcInProjects(nil, validator).UpdateTemplate(s.ctx, ChannelTypeEmail, "id-1",
		s.updateRequest("proj-2"))
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidProject.Code, err.Code)
	s.mockStore.AssertNotCalled(s.T(), "UpdateTemplate", mock.Anything, mock.Anything)
}

func (s *NotificationTemplateServiceTestSuite) TestListTemplatesByProject() {
	s.mockStore.On("CountTemplatesByProject", mock.Anything, ChannelTypeEmail, testProjectID).Return(2, nil)
	s.mockStore.On("ListTemplatesByProject", mock.Anything, ChannelTypeEmail, testProjectID, 1, 0).
		Return([]templateDAO{s.storedTemplate()}, nil)

	list, err := s.svc.ListTemplatesByProject(s.ctx, ChannelTypeEmail, testProjectID, 1, 0)
	s.Require().Nil(err)
	s.Equal(2, list.TotalResults)
	s.Require().Len(list.Templates, 1)
	s.Equal(testProjectID, list.Templates[0].ProjectID)
	s.Require().NotEmpty(list.Links)
	s.Contains(list.Links[0].Href, "projectId="+testProjectID)
}

func (s *NotificationTemplateServiceTestSuite) TestListTemplatesByProject_StoreError() {
	s.mockStore.On("CountTemplatesByProject", mock.Anything, ChannelTypeEmail, testProjectID).
		Return(0, errors.New("db down"))

	_, err := s.svc.ListTemplatesByProject(s.ctx, ChannelTypeEmail, testProjectID, 10, 0)
	s.Require().NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestProjectHasTemplates() {
	s.mockStore.On("CountTemplatesByProject", mock.Anything, ChannelTypeEmail, testProjectID).Return(0, nil).Maybe()
	s.mockStore.On("CountTemplatesByProject", mock.Anything, ChannelTypeSMS, testProjectID).Return(1, nil)

	has, err := s.svc.ProjectHasTemplates(s.ctx, testProjectID)
	s.Require().Nil(err)
	s.True(has)
}

func (s *NotificationTemplateServiceTestSuite) TestProjectHasTemplates_None() {
	s.mockStore.On("CountTemplatesByProject", mock.Anything, mock.Anything, testProjectID).Return(0, nil)

	has, err := s.svc.ProjectHasTemplates(s.ctx, testProjectID)
	s.Require().Nil(err)
	s.False(has)
}

func (s *NotificationTemplateServiceTestSuite) TestProjectHasTemplates_StoreError() {
	s.mockStore.On("CountTemplatesByProject", mock.Anything, mock.Anything, testProjectID).
		Return(0, errors.New("db down"))

	_, err := s.svc.ProjectHasTemplates(s.ctx, testProjectID)
	s.Require().NotNil(err)
	s.Equal(tidcommon.InternalServerError.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestProjectHasTemplates_CompositeLimitExceeded() {
	s.mockStore.On("CountTemplatesByProject", mock.Anything, mock.Anything, testProjectID).
		Return(0, errResultLimitExceededInCompositeMode)

	has, err := s.svc.ProjectHasTemplates(s.ctx, testProjectID)
	s.Require().Nil(err)
	s.True(has, "a project with more templates than a composite read returns still has templates")
}

func (s *NotificationTemplateServiceTestSuite) TestListTemplatesByProject_EmptyProjectListsNone() {
	list, err := s.svc.ListTemplatesByProject(s.ctx, ChannelTypeEmail, "", 10, 0)
	s.Require().Nil(err)
	s.Zero(list.TotalResults)
	s.Empty(list.Templates)
	s.mockStore.AssertNotCalled(s.T(), "ListTemplates", mock.Anything, mock.Anything, mock.Anything, mock.Anything)

	_, err = s.svc.ListTemplatesByProject(s.ctx, ChannelTypeEmail, "", 0, 0)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidLimit.Code, err.Code)
}

func (s *NotificationTemplateServiceTestSuite) TestCreateTemplate_RefusesAnOverlongProjectWithoutProjects() {
	request := s.projectRequest("")
	request.ProjectID = strings.Repeat("p", projectscope.MaxProjectIDLength+1)

	_, err := s.svc.CreateTemplate(s.ctx, ChannelTypeEmail, request)
	s.Require().NotNil(err)
	s.Equal(ErrorInvalidProject.Code, err.Code)
}
