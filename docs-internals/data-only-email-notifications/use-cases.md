# Data-Only Email Notifications Use Cases

- **Status:** Draft
- **Version:** 0.3
- **Related documents:** [Specification](spec.md), [Feature issue #7244](https://github.com/thunder-id/thunderid/issues/7244), [design discussion #7254](https://github.com/thunder-id/thunderid/discussions/7254), [HTTP email provider use cases](../connections/http-email-provider/use-cases.md)

## Problem

Some organizations render every email they send in one system, with their own templates, branding, languages and analytics. ThunderID always writes identity emails itself. These organizations then keep a second copy of their email design in ThunderID, and identity emails miss what their own system gives every other email.

They want ThunderID to hand over the data of a notification and leave the email to them.

## Actors

| Actor | Goal |
|---|---|
| Administrator | Chooses which notifications ThunderID renders and which it hands over as data. |
| Platform team | Runs the service that receives the data, and renders and sends the email. |
| Security team | Knows which values leave ThunderID and that no value can redirect a notification. |
| End user | Gets identity emails that look like every other email from the organization. |

## Use cases

### UC1. Hand a notification over as data

As an administrator, I want to switch an email template to JSON and choose the values it sends, so that our notification service renders the email.

The flow doesn't change apart from the provider and template it names.

### UC2. Match the names our service expects

As a platform team, I want to choose the notification's name and the field names and structure of its data, so that our service gets the names it already uses instead of ThunderID's.

ThunderID fixes the shape of the request around the data, and sets the sender and the recipient itself.

### UC3. Move one notification at a time

As an administrator, I want some templates in JSON and others in HTML behind the same provider, so that we can move notifications to our service gradually.

### UC4. Send only what is needed

As a security team, I want only the values written in the template to leave ThunderID, so that profile data and identity provider claims aren't shared by accident.

A value from a user or an identity provider, such as a display name, can never change where the notification goes. It can still contain markup, so the receiving service treats every value as untrusted input.

### UC5. Hand over account security notices

As an administrator, I want account lock notices to go to the same service, so that users don't mistake them for phishing.

These notices use the templates named in the account access settings and the deployment's default email sender.

## Not covered here

- Writing the whole request in the template to call a vendor's API directly. A relay maps the request to the vendor's format.
- Text messages (SMS).
- Sending the recipient's language.
