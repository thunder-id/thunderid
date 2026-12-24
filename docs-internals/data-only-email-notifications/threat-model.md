# Data-Only Email Notifications Threat Model

This model covers JSON email templates: saving one, resolving its data, and handing that data to an email provider.

## Overview

A JSON email template holds the data of a notification. ThunderID resolves it and an HTTP email provider sends it in a fixed request with the scenario, the sender and the recipient. The data can hold one-time codes, sign-in links and personal data. The security-relevant behaviour is which values leave ThunderID, and that no value can change the request or its recipient.

Cross-cutting concerns covered elsewhere: the endpoint, its credential, HTTPS, redirects and private addresses ([HTTP Email Provider specification](../connections/http-email-provider/spec.md)); template storage and permissions ([Notification Templates specification](../notification-templates/spec.md)); and the flows that issue codes and links. These are trust inputs here and are not re-analysed.

## Scope

This model covers:
- Saving a JSON template through the API, the Console or a template document.
- Resolving its values and building the request.
- Refusing the data in the SMTP client.

Out of scope (see the referenced companion models):
- Configuring an HTTP email provider and sending a request to its endpoint.
- HTML templates.
- What the receiving system does with the data.

## Architecture

```mermaid
flowchart LR
  subgraph Untrusted["Outside ThunderID"]
    USER[End user]
    IDP[Federated identity provider]
    EP[Provider endpoint]
  end
  subgraph Admin["Administrators (authenticated)"]
    ADM[Template administrator]
  end
  subgraph Trusted["ThunderID (trust boundary)"]
    TPL[Template service]
    ST[(Template store)]
    FLOW[Email step / account-lock notifier]
    RENDER[Template renderer]
    SEND[HTTP email client]
  end
  ADM -->|HTTPS, management token| TPL
  TPL --> ST
  ST --> RENDER
  USER -->|flow inputs| FLOW
  IDP -->|claims| FLOW
  FLOW --> RENDER
  FLOW --> SEND
  SEND -->|HTTPS, provider credential| EP
```

### Components

| Component | Task |
| --- | --- |
| Template service | Checks that the body is a JSON object with placeholders only in string values. |
| Template renderer | Puts values into the parsed JSON, fails if one is missing, and encodes the result. |
| Email step and account-lock notifier | Resolve the recipient and pass it separately from the data. |
| HTTP email client | Builds the request around the data. |

### Actors

#### Actors

| Actor | Description | Roles or permissions |
| --- | --- | --- |
| Template administrator | Chooses the data a template sends. | `system:notificationtemplate` |
| End user | Supplies inputs and profile values that can become data. | None |
| Federated identity provider | Supplies claims, sent only if a template uses them. | N/A |
| Provider endpoint | Receives the request and renders the email. | Authenticated by the provider's credential |

#### Entitlement matrix

| Actor | Choose which values are sent | Influence a value | Change the recipient or endpoint | Receive the request |
| --- | --- | --- | --- | --- |
| Template administrator | [Yes] | [No] | [No] | [No] |
| End user | [No] | [Yes] | [No] | [No] |
| Federated identity provider | [No] | [Yes], if a template uses a claim | [No] | [No] |
| Provider endpoint | [No] | [No] | [No] | [Yes] |

### External Dependencies (not owned)

| Dependency | Description (usage, purpose, authentication, authorization, security) |
| --- | --- |
| Provider endpoint | A notification service or relay, trusted with every value the request carries. |

## Threats and mitigations

### Out-of-scope interactions and risks

- Reading or redirecting the request in transit, and misuse of the provider's credential: owned by the HTTP email provider.
- Brute force or replay of codes and links: owned by the flows that issue them.

### Interactions

#### 01: Saving a JSON template

**Description**

A template administrator saves an email template with content type `json`. The service checks that the body is a JSON object within the length limit, with only `{{ctx(...)}}` and `{{t(...)}}` placeholders, and only inside string values. An optional scenario name is plain text, without placeholders.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| Template administrator | Template service | `NOTIFICATION_TEMPLATE` row |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant A as Template administrator
  participant T as Template service
  participant D as Template store
  A->>T: content type and body
  T->>T: check JSON object and placeholders
  T->>D: store as written
  T->>A: template, or an NTM error
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-Low] | Configuration, no runtime values |
| Communication medium | [M-NT], [M-DB] | |
| Transport security | [TLS] | The deployment's management listener |
| Authentication | Management token | |
| Accessibility | [Restricted] | |
| Authorization and Access Control | `system:notificationtemplate` | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Privacy Risk] | A template administrator adds values that send more personal data than the receiving system needs | [Yes] | Choosing the data is the administrator's authority. The docs advise sending only what the receiving system uses. Recorded as a residual |
| 2 | [Information Disclosure] | An administrator types an API key into the data, where it is stored and exported as written | [Yes] | The provider's `authentication` block holds credentials, and the docs say so. Recorded as a residual |
| 3 | [Operational Risk] | Switching a template to JSON stops the emails of flows that send it through SMTP | [Yes] | The Console says that every flow using the template is affected, and warns on a Send Email step that pairs it with SMTP. The failed send is logged. Recorded as a residual |

#### 02: Resolving and sending the data

**Description**

The email step or the account-lock notifier resolves the recipient, then asks the renderer to resolve the template. The renderer parses the JSON, puts each value into its string and encodes the result. The HTTP email client places it in the `data` field of the request, beside the scenario, the sender and the recipient. The SMTP client refuses it.

**Assets involved**

| Initiator | Intermediate | Target |
| --- | --- | --- |
| End user, federated identity provider | Email step or notifier, renderer, HTTP email client | Provider endpoint |

**Data flow**

```mermaid
sequenceDiagram
  autonumber
  participant U as End user or IdP
  participant E as Email step
  participant R as Template renderer
  participant C as HTTP email client
  participant X as Endpoint
  U->>E: inputs, profile values, claims
  E->>R: Resolve(handle, values)
  R->>E: data, or a missing-value error
  E->>C: recipient, scenario, data
  C->>X: HTTPS POST
```

**Security considerations**

| Area | Response | Comments |
| --- | --- | --- |
| Data confidentiality | [C-High] | Codes, links and personal data |
| Communication medium | [M-IN], [M-NT] | In process, then to the endpoint |
| Transport security | [TLS] | Owned by the HTTP email provider |
| Authentication | The provider's `httpauth` method | |
| Accessibility | [Public] | The endpoint is typically outside ThunderID's network |
| Authorization and Access Control | The template and provider are fixed by configuration, not by the user | |

**Threat assessment**

| ID | Category | Threat | Materializable | Mitigation / comment |
| --- | --- | --- | --- | --- |
| 1 | [Tampering] | A value such as a display name closes its string and adds or changes a field | [No] | Values are put into parsed JSON and written by the encoder, and placeholders in field names are refused |
| 2 | [Spoofing] | A value or a template redirects a code or link to another recipient | [No] | `to` is written by ThunderID from the resolved recipient, outside `data` |
| 3 | [Tampering] | A value chooses which notification the receiving system renders | [No] | The scenario is fixed on the template and can't hold a placeholder |
| 4 | [Privacy Risk] | Claims or internal runtime values are sent without anyone choosing them | [No] | Only values written in the template are resolved |
| 5 | [Operational Risk] | A notification is sent without its code or link and recorded as sent | [No] | A missing value fails the resolution and nothing is sent. An empty value is sent only where the sender supplies an empty one, such as the duration of a permanent lock |
| 6 | [Tampering] | A value carries markup that the receiving system puts unescaped into its email | [Yes] | Values are sent raw, because ThunderID doesn't know the receiving system's format. The docs say to escape them. Recorded as a residual |
| 7 | [Tampering] | The receiving system treats a value that ThunderID hasn't verified, such as an identity provider's claim, as verified | [Yes] | The docs say that values can be unverified. Recorded as a residual |
| 8 | [Information Disclosure] | The data is delivered as a readable email through SMTP | [No] | The SMTP client refuses data before it connects |
| 9 | [Information Disclosure] | Codes or personal data reach the logs | [No] | The data and the request body are never logged |

## Security Review Checklist

A review aid that complements the threat models and the self-assessment. Guidance follows the [OWASP Top 10 Proactive Controls](https://top10proactive.owasp.org/).

### Security considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are all inputs and outputs validated (syntactic and semantic)? | [Yes] | The JSON body and its placeholders on save; missing values before a send |
| 2 | Are rate limits in place where necessary? | [N/A] | Sends are driven by flows, whose rate limits are owned elsewhere |
| 3 | Are permissions, roles, and entitlements defined on the principle of least privilege and business need? | [Yes] | Existing template permissions |
| 4 | Are authentication and authorization validated at both the UI and API layers, front end and back end, before granting access to resources? | [Yes] | The API enforces them; the Console relies on the API |
| 5 | Are proper isolations in place between components to ensure least-privilege access and reduce the blast radius against lateral movement? | [Yes] | The template can't set the endpoint, the sender or the recipient |
| 6 | Have any default credentials been changed, and are default superuser or root accounts not in use (when using third-party components)? | [N/A] | |
| 7 | Has the implementation followed best-practice guidelines (OWASP, Kubernetes, vendor, or technology provider)? | [Yes] | OWASP injection guidance |
| 8 | Are secrets, credentials, and internal-only material kept out of the public source tree and its git history? | [Yes] | |
| 9 | Was a security-focused code review conducted for this change, and have the findings been addressed? | [No] | To be done at implementation |
| 10 | Is Static Analysis (SAST) or IaC scanning conducted, and are findings addressed? | [No] | To be done at implementation |
| 11 | Is Software Composition Analysis (SCA) conducted or integrated into the repository, and are findings addressed (for example FOSSA, Trivy)? | [N/A] | No new dependency |
| 12 | Is Dynamic (DAST) or API scanning conducted on a non-production setup, and are findings addressed? | [No] | To be done at implementation |
| 13 | Are audit logs generated in a standardized format for critical functionality, and available to authorized users to trace critical events and aid incident response? Note the retention period in Comments. | [Partial] | Template changes are audited; sends are not |
| 14 | Do audit logs for critical configuration changes record the difference between the old and new versions? | [No] | Template audit events don't record a diff |
| 15 | Are data in transit and at rest encrypted? | [Yes] | HTTPS; the provider's credential encrypted at rest |
| 16 | Are sensitive values such as credentials and keys stored in a secret store or vault? | [Partial] | Encrypted in the database, not an external vault, as for every sender |
| 17 | Is personal, sensitive, or confidential data kept out of logs? | [Yes] | Recipient masked; data, response bodies and URLs not logged |
| 18 | Have users been given clear instructions for secure usage? | [Yes] | The notification guides cover minimal data, credentials, unverified values and escaping |

### Business impact and resilience

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Has a business impact analysis been done to identify resilience requirements (maximum tolerable downtime, uptime, RPO, RTO)? | [N/A] | Left to the deployer. Email-dependent flows are only as available as the endpoint |

### Dependency and component health

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Are dependencies, base images, and runtimes monitored for known vulnerabilities and kept current (for example automated dependency scanning), and are findings addressed? | [Yes] | No new dependency |
| 2 | Are any End-of-Life or End-of-Service components in use? | [No] | |
| 3 | Is hardening guidance published for operators who deploy the project (optional)? | [No] | Covered by item 18 |

### Privacy considerations

| # | Consideration | State | Comments |
| --- | --- | --- | --- |
| 1 | Is the purpose and legal basis for processing personal data clearly defined? | [N/A] | Set by the deployment that sends data to its endpoint |
| 2 | Are the collection, storage, processing, sharing, archival, and disposal of personal data aligned with the data minimization principle? | [Yes] | Only the values written in the template are sent |
| 3 | Is personal data stored securely? | [N/A] | The request is not stored |
| 4 | Are privacy notices updated to reflect any new processing or changes to purpose and legal basis? | [N/A] | The deployment's responsibility |
| 5 | Is access to personal data granted on a need-to-know basis? | [Yes] | Only the provider's endpoint receives the request |
| 6 | Are data retention requirements considered? | [N/A] | Nothing is retained by ThunderID |
| 7 | Is there a process to dispose of personal data on request in a timely manner while meeting retention requirements? | [N/A] | |
| 8 | Are records of personal-data processing maintained in the project's data inventory or records of processing? | [N/A] | |

## Residual risks (open items)

| Risk | Description | Current Status | Recommendation |
| --- | --- | --- | --- |
| Too much data | A template can send more personal data than needed (01.1). | Accepted | The docs advise minimal data |
| Secrets in the data | A key typed into a template isn't protected (01.2). | Accepted | The docs direct credentials to the provider's `authentication` |
| JSON template with SMTP | Emails stop when a shared template is switched (01.3). | Accepted | The Console warns, and the log names the cause |
| Raw values | The receiving system must escape values (02.6). | Accepted | The docs state it |
| Unverified values | ThunderID hasn't verified some values, such as identity provider claims (02.7). | Accepted | The docs state it |

## Appendix

- Sample requests and configurations: see the [specification](spec.md).
- References: [HTTP Email Provider specification](../connections/http-email-provider/spec.md), [Notification Templates specification](../notification-templates/spec.md).

## Change log

| Version | Date | Change |
|---|---|---|
| 0.1 | 2026-12-07 | Initial threat model. |
| 0.2 | 2026-12-22 | Covers JSON templates only. The HTTP email provider is out of scope. |
