-- Table to store Entity Schemas (user/agent categories)
CREATE TABLE "ENTITY_TYPES" (
    DEPLOYMENT_ID   VARCHAR(255) NOT NULL,
    ID          VARCHAR(36) NOT NULL,
    CATEGORY    VARCHAR(50) NOT NULL,
    NAME        VARCHAR(100) NOT NULL,
    HANDLE      VARCHAR(100) NOT NULL,
    OU_ID       VARCHAR(36) NOT NULL,
    ALLOW_SELF_REGISTRATION INTEGER NOT NULL DEFAULT 0,
    SCHEMA_DEF  TEXT NOT NULL,
    SYSTEM_ATTRIBUTES TEXT,
    CREATED_AT  TEXT DEFAULT (datetime('now')),
    UPDATED_AT  TEXT DEFAULT (datetime('now')),
    UNIQUE (HANDLE, CATEGORY, DEPLOYMENT_ID),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Composite index for deployment + category + OU-based entity type lookups
CREATE INDEX idx_entity_schemas_deployment_category_ou ON "ENTITY_TYPES" (DEPLOYMENT_ID, CATEGORY, OU_ID);

-- An organization unit has at most one agent type. A partial index rather than a table constraint,
-- because the rule covers only the agent category; user types are not limited per organization unit.
CREATE UNIQUE INDEX idx_entity_types_agent_deployment_ou
    ON "ENTITY_TYPES" (DEPLOYMENT_ID, OU_ID)
    WHERE CATEGORY = 'agent';

-- Table to store Roles
CREATE TABLE "ROLE" (
    DEPLOYMENT_ID           VARCHAR(255) NOT NULL,
    ID                  VARCHAR(36) NOT NULL,
    OU_ID               VARCHAR(36) NOT NULL,
    PROJECT_ID          VARCHAR(36),
    NAME                VARCHAR(50) NOT NULL,
    DESCRIPTION         VARCHAR(255),
    CREATED_AT          TEXT DEFAULT (datetime('now')),
    UPDATED_AT          TEXT DEFAULT (datetime('now')),
    CONSTRAINT unique_role_ou_name UNIQUE (OU_ID, NAME, DEPLOYMENT_ID),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Composite index for deployment + OU lookups (supports UNIQUE constraint checks)
CREATE INDEX idx_role_ou_deployment ON "ROLE" (DEPLOYMENT_ID, OU_ID);

-- Composite index for listing the roles of a project
CREATE INDEX idx_role_project ON "ROLE" (DEPLOYMENT_ID, PROJECT_ID);

-- Table to store Role permissions
CREATE TABLE "ROLE_PERMISSION" (
    DEPLOYMENT_ID       VARCHAR(255) NOT NULL,
    ROLE_ID             VARCHAR(36) NOT NULL,
    RESOURCE_SERVER_ID  VARCHAR(36) NOT NULL,
    PERMISSION          VARCHAR(1000) NOT NULL,
    CREATED_AT          TEXT DEFAULT (datetime('now')),
    PRIMARY KEY (ROLE_ID, DEPLOYMENT_ID, RESOURCE_SERVER_ID, PERMISSION),
    FOREIGN KEY (DEPLOYMENT_ID, ROLE_ID)
        REFERENCES "ROLE" (DEPLOYMENT_ID, ID) ON DELETE CASCADE
);

-- Index for resource server queries with deployment isolation on ROLE_PERMISSION
CREATE INDEX idx_role_permission_resource_server ON "ROLE_PERMISSION" (RESOURCE_SERVER_ID, DEPLOYMENT_ID);

-- Table to store Role assignments (to entities and groups). ASSIGNMENT_OU_ID is the organization unit
-- the assignment was made in: the role's owner, or an organization unit the role is shared with.
-- SHARING_POLICY_ID is the sharing policy that mandates the assignment, or '' for a direct assignment.
CREATE TABLE "ROLE_ASSIGNMENT" (
    DEPLOYMENT_ID       VARCHAR(255) NOT NULL,
    ROLE_ID         VARCHAR(36) NOT NULL,
    ASSIGNMENT_OU_ID VARCHAR(36) NOT NULL,
    ASSIGNEE_TYPE   VARCHAR(6)  NOT NULL CHECK (ASSIGNEE_TYPE IN ('entity', 'group')),
    ASSIGNEE_ID     VARCHAR(36) NOT NULL,
    SHARING_POLICY_ID VARCHAR(36) NOT NULL DEFAULT '',
    CREATED_AT      TEXT DEFAULT (datetime('now')),
    UPDATED_AT      TEXT DEFAULT (datetime('now')),
    PRIMARY KEY (ROLE_ID, DEPLOYMENT_ID, ASSIGNMENT_OU_ID, ASSIGNEE_TYPE, ASSIGNEE_ID, SHARING_POLICY_ID)
);

-- Index for removing the assignments a sharing policy mandates, with deployment isolation
CREATE INDEX idx_role_assignment_sharing_policy ON "ROLE_ASSIGNMENT" (DEPLOYMENT_ID, SHARING_POLICY_ID);

-- Index for looking up an assignee's role assignments, optionally in one organization unit, with deployment isolation
CREATE INDEX idx_role_assignment_assignee ON "ROLE_ASSIGNMENT" (DEPLOYMENT_ID, ASSIGNEE_TYPE, ASSIGNEE_ID, ASSIGNMENT_OU_ID);

-- Table to store theme configurations.
CREATE TABLE "THEME" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    DISPLAY_NAME VARCHAR(255) NOT NULL,
    HANDLE VARCHAR(255) NOT NULL,
    PROJECT_ID VARCHAR(36),
    DESCRIPTION VARCHAR(512),
    THEME TEXT NOT NULL,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    UNIQUE (DEPLOYMENT_ID, HANDLE),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Index for deployment isolation on THEME
CREATE INDEX idx_theme_deployment_id ON "THEME" (DEPLOYMENT_ID);

-- Composite index for listing the themes of a project
CREATE INDEX idx_theme_project ON "THEME" (DEPLOYMENT_ID, PROJECT_ID);

-- Unique index for theme handle per deployment
CREATE UNIQUE INDEX idx_theme_handle_deployment ON "THEME" (HANDLE, DEPLOYMENT_ID);

-- Table to store layout configurations.
CREATE TABLE "LAYOUT" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    DISPLAY_NAME VARCHAR(255) NOT NULL,
    HANDLE VARCHAR(255) NOT NULL,
    PROJECT_ID VARCHAR(36),
    DESCRIPTION VARCHAR(512),
    LAYOUT TEXT NOT NULL,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    UNIQUE (DEPLOYMENT_ID, HANDLE),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Index for deployment isolation on LAYOUT
CREATE INDEX idx_layout_deployment_id ON "LAYOUT" (DEPLOYMENT_ID);

-- Unique index for layout handle per deployment
CREATE UNIQUE INDEX idx_layout_handle_deployment ON "LAYOUT" (HANDLE, DEPLOYMENT_ID);

-- Composite index for listing the layouts of a project
CREATE INDEX idx_layout_project ON "LAYOUT" (DEPLOYMENT_ID, PROJECT_ID);

-- Table to store the VC settings of a project (openid4vc_settings). A project has at most one.
CREATE TABLE "OPENID4VC_SETTINGS" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    PROJECT_ID VARCHAR(36) NOT NULL,
    SETTINGS TEXT NOT NULL,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    UNIQUE (DEPLOYMENT_ID, PROJECT_ID),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Table to store inbound client configurations for an entity.
CREATE TABLE "INBOUND_CLIENT" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ENTITY_ID VARCHAR(36) NOT NULL,
    AUTH_FLOW_ID VARCHAR(100) NOT NULL,
    DEVICE_GRANT_FLOW_ID VARCHAR(100),
    CIBA_FLOW_ID VARCHAR(100),
    REGISTRATION_FLOW_ID VARCHAR(100),
    IS_REGISTRATION_FLOW_ENABLED CHAR(1) DEFAULT '1',
    RECOVERY_FLOW_ID VARCHAR(100),
    IS_RECOVERY_FLOW_ENABLED CHAR(1) DEFAULT '0',
    SIGNOUT_FLOW_ID VARCHAR(100),
    THEME_ID VARCHAR(36),
    LAYOUT_ID VARCHAR(36),
    PROPERTIES TEXT,
    PRIMARY KEY (DEPLOYMENT_ID, ENTITY_ID)
);

-- Index for efficient lookups by theme.
CREATE INDEX idx_inbound_client_theme_id ON "INBOUND_CLIENT"(THEME_ID);

-- Index for efficient lookups by layout.
CREATE INDEX idx_inbound_client_layout_id ON "INBOUND_CLIENT"(LAYOUT_ID);

-- Table to store OAuth inbound profile for an entity.
CREATE TABLE "OAUTH_INBOUND_PROFILE" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ENTITY_ID VARCHAR(36) NOT NULL,
    OAUTH_CONFIG TEXT,
    PRIMARY KEY (ENTITY_ID, DEPLOYMENT_ID),
    FOREIGN KEY (DEPLOYMENT_ID, ENTITY_ID)
        REFERENCES "INBOUND_CLIENT" (DEPLOYMENT_ID, ENTITY_ID) ON DELETE CASCADE
);

-- Table to store identity providers.
CREATE TABLE "IDP" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    NAME VARCHAR(255) NOT NULL,
    DESCRIPTION VARCHAR(500),
    TYPE VARCHAR(20) NOT NULL,
    OU_ID VARCHAR(36) NOT NULL,
    PROPERTIES TEXT,
    ATTRIBUTE_CONFIGURATION TEXT,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Composite index for name-based IDP lookups
CREATE INDEX idx_idp_name_deployment ON "IDP" (DEPLOYMENT_ID, NAME);

-- Expression index for issuer-based IDP lookups
CREATE INDEX idx_idp_issuer ON "IDP" (DEPLOYMENT_ID, json_extract(PROPERTIES, '$.issuer.value'));

-- Table to store notification senders.
CREATE TABLE "NOTIFICATION_SENDER" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    NAME VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    DESCRIPTION VARCHAR(500),
    TYPE VARCHAR(20) NOT NULL,
    OU_ID VARCHAR(36) NOT NULL,
    PROVIDER VARCHAR(20) NOT NULL,
    PROPERTIES TEXT,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Composite index for name-based notification sender lookups
CREATE INDEX idx_notification_sender_name_deployment ON "NOTIFICATION_SENDER" (DEPLOYMENT_ID, NAME);

-- Table to store external authorization PDP connections.
CREATE TABLE "AUTHORIZATION_PDP_CONNECTION" (
	DEPLOYMENT_ID VARCHAR(255) NOT NULL,
	ID VARCHAR(36) PRIMARY KEY,
	NAME VARCHAR(255) NOT NULL,
	DESCRIPTION VARCHAR(500),
	TYPE VARCHAR(50) NOT NULL,
	OU_ID VARCHAR(36) NOT NULL,
	PROPERTIES TEXT NOT NULL,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now'))
);

-- Unique constraint: Authorization PDP provider names must be unique per provider type and deployment.
CREATE UNIQUE INDEX idx_authorization_pdp_connection_type_name_deployment
	ON "AUTHORIZATION_PDP_CONNECTION" (DEPLOYMENT_ID, TYPE, NAME);

-- Table to store outbound HTTP endpoint connections. Secret values in PROPERTIES are encrypted.
CREATE TABLE "HTTP_CONNECTION" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID            VARCHAR(36) NOT NULL,
    NAME          VARCHAR(255) NOT NULL,
    DESCRIPTION   VARCHAR(500),
    OU_ID         VARCHAR(36) NOT NULL,
    PROPERTIES    TEXT NOT NULL,
    CREATED_AT    TEXT DEFAULT (datetime('now')),
    UPDATED_AT    TEXT DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Unique constraint: HTTP connection names must be unique per deployment.
CREATE UNIQUE INDEX idx_http_connection_name_deployment
    ON "HTTP_CONNECTION" (DEPLOYMENT_ID, NAME);

-- Table to store certificates associated with various entities.
CREATE TABLE "CERTIFICATE" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    REF_TYPE VARCHAR(20) NOT NULL,
    REF_ID VARCHAR(2048) NOT NULL,
    TYPE VARCHAR(20) NOT NULL,
    VALUE TEXT NOT NULL,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    UNIQUE (REF_TYPE, REF_ID, DEPLOYMENT_ID),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Table to store resource servers.
CREATE TABLE "RESOURCE_SERVER" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    OU_ID VARCHAR(36) NOT NULL,
    PROJECT_ID VARCHAR(36),
    NAME VARCHAR(100) NOT NULL,
    DESCRIPTION TEXT,
    IDENTIFIER VARCHAR(2048) NOT NULL,
    TYPE VARCHAR(20) CHECK (TYPE IS NULL OR TYPE IN ('API', 'MCP', 'CUSTOM')),
    PROPERTIES TEXT,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    UNIQUE (OU_ID, NAME, DEPLOYMENT_ID),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Composite index for name-based resource server lookups
CREATE INDEX idx_resource_server_name_deployment ON "RESOURCE_SERVER" (DEPLOYMENT_ID, NAME);

-- Composite index for listing the resource servers of a project
CREATE INDEX idx_resource_server_project ON "RESOURCE_SERVER" (DEPLOYMENT_ID, PROJECT_ID);

-- Unique constraint: Resource server identifier must be unique per deployment
CREATE UNIQUE INDEX uq_resource_server_identifier
    ON "RESOURCE_SERVER"(IDENTIFIER, DEPLOYMENT_ID);

-- Table to store RFC 9396 authorization details types.
CREATE TABLE "AUTHORIZATION_DETAIL_TYPE" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    TYPE VARCHAR(512) NOT NULL,
    NAME VARCHAR(100) NOT NULL,
    DESCRIPTION TEXT,
    VERSION INTEGER NOT NULL DEFAULT 1,
    SCHEMA_DEFINITION TEXT NOT NULL,
    PROJECT_ID VARCHAR(36),
    PROPERTIES TEXT,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Unique constraint: an authorization details type value is unique per deployment
CREATE UNIQUE INDEX uq_authorization_detail_type
    ON "AUTHORIZATION_DETAIL_TYPE"(DEPLOYMENT_ID, TYPE);

-- Composite index for listing the authorization details types of a project
CREATE INDEX idx_authorization_detail_type_project ON "AUTHORIZATION_DETAIL_TYPE" (DEPLOYMENT_ID, PROJECT_ID);

-- Table to store resources within resource servers.
CREATE TABLE "RESOURCE" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    RESOURCE_SERVER_ID VARCHAR(36) NOT NULL,
    PARENT_RESOURCE_ID VARCHAR(36),
    NAME VARCHAR(100) NOT NULL,
    HANDLE VARCHAR(100) NOT NULL,
    DESCRIPTION TEXT,
    PROPERTIES TEXT,
    PERMISSION VARCHAR(1000) NOT NULL,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),

    FOREIGN KEY (DEPLOYMENT_ID, RESOURCE_SERVER_ID)
        REFERENCES "RESOURCE_SERVER" (DEPLOYMENT_ID, ID)
        ON DELETE RESTRICT
        ON UPDATE CASCADE,
    FOREIGN KEY (DEPLOYMENT_ID, PARENT_RESOURCE_ID)
        REFERENCES "RESOURCE" (DEPLOYMENT_ID, ID)
        ON DELETE RESTRICT
        ON UPDATE CASCADE,
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Composite index for resource server + deployment queries (list, count, and handle checks)
CREATE INDEX idx_resource_server_deployment ON "RESOURCE" (RESOURCE_SERVER_ID, DEPLOYMENT_ID);

-- Unique constraint: Resource handle must be unique under the same parent per deployment
CREATE UNIQUE INDEX uq_resource_handle_with_parent
    ON "RESOURCE"(RESOURCE_SERVER_ID, PARENT_RESOURCE_ID, HANDLE, DEPLOYMENT_ID)
    WHERE PARENT_RESOURCE_ID IS NOT NULL;

-- Unique constraint: Root-level resource handles must be unique per resource server per deployment
CREATE UNIQUE INDEX uq_resource_handle_null_parent
    ON "RESOURCE"(RESOURCE_SERVER_ID, HANDLE, DEPLOYMENT_ID)
    WHERE PARENT_RESOURCE_ID IS NULL;

-- Table to store actions at resource server or resource level.
CREATE TABLE "ACTION" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    RESOURCE_SERVER_ID VARCHAR(36) NOT NULL,
    RESOURCE_ID VARCHAR(36),
    NAME VARCHAR(100) NOT NULL,
    HANDLE VARCHAR(100) NOT NULL,
    DESCRIPTION TEXT,
    PERMISSION VARCHAR(1000) NOT NULL,
    PROPERTIES TEXT,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),

    FOREIGN KEY (DEPLOYMENT_ID, RESOURCE_SERVER_ID)
        REFERENCES "RESOURCE_SERVER" (DEPLOYMENT_ID, ID)
        ON DELETE RESTRICT
        ON UPDATE CASCADE,
    FOREIGN KEY (DEPLOYMENT_ID, RESOURCE_ID)
        REFERENCES "RESOURCE" (DEPLOYMENT_ID, ID)
        ON DELETE RESTRICT
        ON UPDATE CASCADE,
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Composite index for action list/count queries filtered by resource server + deployment + resource
CREATE INDEX idx_action_server_deployment ON "ACTION" (RESOURCE_SERVER_ID, DEPLOYMENT_ID, RESOURCE_ID);

-- Unique constraint: Server-level action handles must be unique per resource server per deployment
CREATE UNIQUE INDEX uq_action_server_handle
    ON "ACTION"(RESOURCE_SERVER_ID, HANDLE, DEPLOYMENT_ID)
    WHERE RESOURCE_ID IS NULL;

-- Unique constraint: Resource-level action handles must be unique per resource per deployment
CREATE UNIQUE INDEX uq_action_resource_handle
    ON "ACTION"(RESOURCE_ID, HANDLE, DEPLOYMENT_ID)
    WHERE RESOURCE_ID IS NOT NULL;

-- Table to store active flow definitions
CREATE TABLE "FLOW" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    HANDLE VARCHAR(100) NOT NULL,
    NAME VARCHAR(100) NOT NULL,
    FLOW_TYPE VARCHAR(50) NOT NULL,
    ACTIVE_VERSION INTEGER NOT NULL,
    OU_ID VARCHAR(36) NOT NULL,
    PROJECT_ID VARCHAR(36),
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    UNIQUE (HANDLE, FLOW_TYPE, DEPLOYMENT_ID),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Composite index for flow type + deployment queries
CREATE INDEX idx_flow_type_deployment ON "FLOW" (DEPLOYMENT_ID, FLOW_TYPE);

-- Composite index for project-based flow listing
CREATE INDEX idx_flow_project ON "FLOW" (DEPLOYMENT_ID, PROJECT_ID);

-- Table to store flow version history
CREATE TABLE "FLOW_VERSION" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    FLOW_ID VARCHAR(36) NOT NULL,
    VERSION INTEGER NOT NULL,
    NODES TEXT NOT NULL,
    INTERCEPTORS TEXT,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    PRIMARY KEY (FLOW_ID, VERSION, DEPLOYMENT_ID),
    FOREIGN KEY (DEPLOYMENT_ID, FLOW_ID)
        REFERENCES "FLOW" (DEPLOYMENT_ID, ID)
        ON DELETE CASCADE
);

-- Table to store i18n translations
CREATE TABLE "TRANSLATION" (
    DEPLOYMENT_ID   VARCHAR(255) NOT NULL,
    MESSAGE_KEY     VARCHAR(255) NOT NULL,
    LANGUAGE_CODE   VARCHAR(10) NOT NULL,
    NAMESPACE       VARCHAR(50) NOT NULL DEFAULT 'default',
    VALUE           TEXT NOT NULL,
    CREATED_AT      TEXT DEFAULT (datetime('now')),
    UPDATED_AT      TEXT DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, NAMESPACE, MESSAGE_KEY, LANGUAGE_CODE)
);

-- Index for efficient language and namespace combination lookups
CREATE INDEX idx_translation_lang_namespace ON "TRANSLATION" (DEPLOYMENT_ID, LANGUAGE_CODE, NAMESPACE);

-- Table to store OpenID4VP presentation definitions.
CREATE TABLE "PRESENTATION_DEFINITION" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    HANDLE VARCHAR(255) NOT NULL,
    OU_ID VARCHAR(36) NOT NULL,
    PROJECT_ID VARCHAR(36),
    NAME VARCHAR(255),
    DESCRIPTION VARCHAR(255),
    VCT VARCHAR(512) NOT NULL,
    FORMAT VARCHAR(64) NOT NULL DEFAULT 'dc+sd-jwt',
    CLAIMS TEXT,
    TRUSTED_AUTHORITIES TEXT,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Each presentation definition handle is unique per deployment.
CREATE UNIQUE INDEX idx_openid4vp_pd_handle ON "PRESENTATION_DEFINITION" (DEPLOYMENT_ID, HANDLE);

-- Supports listing the presentation definitions an organization unit owns.
CREATE INDEX idx_openid4vp_pd_ou ON "PRESENTATION_DEFINITION" (DEPLOYMENT_ID, OU_ID);

-- Composite index for listing the presentation definitions of a project
CREATE INDEX idx_openid4vp_pd_project ON "PRESENTATION_DEFINITION" (DEPLOYMENT_ID, PROJECT_ID);

-- Table to store OpenID4VCI credential configurations.
CREATE TABLE "CREDENTIAL_CONFIGURATION" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) NOT NULL,
    HANDLE VARCHAR(255) NOT NULL,
    OU_ID VARCHAR(36) NOT NULL,
    PROJECT_ID VARCHAR(36),
    NAME VARCHAR(255),
    DESCRIPTION VARCHAR(255),
    FORMAT VARCHAR(64) NOT NULL DEFAULT 'dc+sd-jwt',
    VCT VARCHAR(512) NOT NULL,
    CLAIMS TEXT,
    DISPLAY TEXT,
    VALIDITY_SECONDS INTEGER,
    CONFORMANCE_PROFILE VARCHAR(16) NOT NULL DEFAULT '',
    TX_CODE VARCHAR(16) NOT NULL DEFAULT '',
    TX_CODE_CHANNEL VARCHAR(16) NOT NULL DEFAULT '',
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, ID)
);

-- Each credential configuration handle is unique per deployment.
CREATE UNIQUE INDEX idx_openid4vci_cc_handle ON "CREDENTIAL_CONFIGURATION" (DEPLOYMENT_ID, HANDLE);

-- Supports listing the credential configurations an organization unit owns.
CREATE INDEX idx_openid4vci_cc_ou ON "CREDENTIAL_CONFIGURATION" (DEPLOYMENT_ID, OU_ID);

-- Composite index for listing the credential configurations of a project
CREATE INDEX idx_openid4vci_cc_project ON "CREDENTIAL_CONFIGURATION" (DEPLOYMENT_ID, PROJECT_ID);

-- Table to store server-wide configuration
CREATE TABLE "SERVER_CONFIG" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    NAME          VARCHAR(255) NOT NULL,
    VALUE         TEXT         NOT NULL,
    CREATED_AT    TEXT         DEFAULT (datetime('now')),
    UPDATED_AT    TEXT         DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, NAME)
);

-- Named values this deployment holds, for configuration to refer to instead of carrying inline.
--
-- Two tables rather than one with a flag, because the two differ in what may be read back: a
-- variable's value is returned by the API and a secret's never is. Keeping them apart means a query
-- written against variables cannot reach a secret by forgetting a predicate.
CREATE TABLE "VARIABLE" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    NAME          VARCHAR(255) NOT NULL,
    VALUE         TEXT         NOT NULL,
    DESCRIPTION   TEXT,
    CREATED_AT    TEXT         DEFAULT (datetime('now')),
    UPDATED_AT    TEXT         DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, NAME)
);
-- Listing is always scoped to a deployment and ordered by name, which the primary key already
-- serves; this covers the prefix match a filter does.
CREATE INDEX idx_variable_deployment_name ON "VARIABLE" (DEPLOYMENT_ID, NAME);

-- A secret's value is stored encrypted, never in the clear. VALUE therefore holds ciphertext and is
-- meaningless without the deployment's configuration key.
CREATE TABLE "SECRET" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    NAME          VARCHAR(255) NOT NULL,
    VALUE         TEXT         NOT NULL,
    DESCRIPTION   TEXT,
    CREATED_AT    TEXT         DEFAULT (datetime('now')),
    UPDATED_AT    TEXT         DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, NAME)
);
CREATE INDEX idx_secret_deployment_name ON "SECRET" (DEPLOYMENT_ID, NAME);

-- Table to store the gateways this control plane administers. A deployment holds at most
-- server.max_gateways of them, one by default.
CREATE TABLE "GATEWAY" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) PRIMARY KEY,
    NAME VARCHAR(255) NOT NULL,
    BASE_URL TEXT NOT NULL,
    MANAGEMENT_KEY TEXT NOT NULL,
    CA_CERTIFICATE TEXT,
    -- The default gateway, whose URL the console shows for an application's runtime endpoints. At
    -- most one per deployment, which the index below enforces.
    IS_DEFAULT INTEGER NOT NULL DEFAULT 0,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    UPDATED_AT TEXT DEFAULT (datetime('now')),
    UNIQUE (NAME, DEPLOYMENT_ID),
    -- One gateway registers once, and its address is what says which one it is.
    UNIQUE (BASE_URL, DEPLOYMENT_ID)
);

-- At most one gateway of a deployment is the default. A partial index rather than a table
-- constraint, because the rule is about the rows that are the default, not about the column.
CREATE UNIQUE INDEX idx_gateway_default_deployment
    ON "GATEWAY" (DEPLOYMENT_ID)
    WHERE IS_DEFAULT = 1;

-- A captured state of this deployment's configuration, named by a hash of what it captured and
-- ordered per deployment. It is what is applied to a gateway. Its values, when the export carried
-- any, are held encrypted as one secret. CREATED_BY is the id of the user it was
-- captured for; their name is read from the trusted issuer when shown, never stored. Two versions can
-- hold the same configuration: going back to what an older version holds is a new version.
CREATE TABLE "CONFIGURATION_VERSION" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) PRIMARY KEY,
    SEQ INTEGER NOT NULL,
    HASH VARCHAR(64) NOT NULL,
    NAME VARCHAR(255),
    RESOURCES TEXT NOT NULL,
    VARIABLES TEXT,
    NOTE TEXT,
    -- Kept only for upgrades from earlier releases, which marked the current version with it. It is
    -- unused: the latest version is the one with the highest SEQ.
    IS_CURRENT CHAR(1) NOT NULL DEFAULT '0',
    -- Set on a version captured from a selection, which holds only the resources it names. Such a
    -- version is never the one auto apply or "latest" deploys.
    IS_PARTIAL BOOLEAN NOT NULL DEFAULT FALSE,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    CREATED_BY VARCHAR(255),
    UNIQUE (DEPLOYMENT_ID, SEQ)
);

CREATE INDEX idx_configuration_version_hash ON "CONFIGURATION_VERSION" (DEPLOYMENT_ID, HASH);

-- The configuration version each gateway holds, and the one it held before, which is what a revert
-- returns it to, with who applied it. A gateway declared in a file has no GATEWAY row, so there is no foreign key.
CREATE TABLE "GATEWAY_APPLIED_VERSION" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    GATEWAY_ID VARCHAR(36) NOT NULL,
    APPLIED_SEQ INTEGER NOT NULL,
    PREVIOUS_SEQ INTEGER,
    APPLIED_AT TEXT DEFAULT (datetime('now')),
    APPLIED_BY VARCHAR(255),
    -- When each value the applied version refers to was last set, as the gateway's store said at the
    -- apply, so the next apply reports those set again since by comparing the store's own times.
    HELD_VALUES TEXT,
    -- Whether the gateway holds the applied version whole. An apply that left changes out, or whose
    -- import refused some, records the version all the same as partly applied. MASTER_SEQ and
    -- MASTER_HASH name the master the apply left, RESOURCES_HELD of RESOURCES_TOTAL count the
    -- version's resources that master holds as the version has them, and PREVIOUS_MASTER_SEQ is the
    -- master a revert returns the gateway to.
    COMPLETE BOOLEAN NOT NULL DEFAULT TRUE,
    MASTER_SEQ INTEGER,
    MASTER_HASH VARCHAR(64),
    PREVIOUS_MASTER_SEQ INTEGER,
    RESOURCES_HELD INTEGER,
    RESOURCES_TOTAL INTEGER,
    PRIMARY KEY (GATEWAY_ID, DEPLOYMENT_ID)
);

-- One apply or revert at a time per gateway, across every node of this plane: an apply claims the
-- row with a token of its own before it sends anything and clears it when done, and a claim older
-- than an import may take is taken over. PENDING_LATEST records that the latest version is to be
-- applied again once the running apply finishes, for whoever asked while it ran.
CREATE TABLE "GATEWAY_APPLY_LEASE" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    GATEWAY_ID VARCHAR(36) NOT NULL,
    TOKEN VARCHAR(36),
    APPLYING_SINCE TEXT,
    PENDING_LATEST INTEGER NOT NULL DEFAULT 0,
    PENDING_BY VARCHAR(255),
    PRIMARY KEY (DEPLOYMENT_ID, GATEWAY_ID)
);

-- The resources each gateway is set to leave alone: an apply neither writes nor removes them there,
-- until one selects them again. A resource is keyed by its type and its id, or its name when it has
-- none. Its type, id and name are kept too, so one whose removal was held back can still be offered
-- once no version names it. A gateway declared in a file has no GATEWAY row, so there is no foreign
-- key.
CREATE TABLE "GATEWAY_EXCLUDED_RESOURCE" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    GATEWAY_ID VARCHAR(36) NOT NULL,
    RESOURCE_KEY VARCHAR(512) NOT NULL,
    RESOURCE_TYPE VARCHAR(255) NOT NULL,
    RESOURCE_ID VARCHAR(255),
    RESOURCE_NAME VARCHAR(255),
    -- Set by a release that let an apply skip a resource once; such a row was owed to the gateway,
    -- not a standing choice. Read to tell the two apart, never set any more.
    ONCE BOOLEAN NOT NULL DEFAULT FALSE,
    PRIMARY KEY (DEPLOYMENT_ID, GATEWAY_ID, RESOURCE_KEY)
);

-- What each gateway holds, resource by resource: every resource deployed to it as the gateway last
-- accepted it, in RESOURCES, and in MANIFEST one entry per resource saying how it got there and
-- whether the gateway accepted it. Each apply writes a new row, numbered per gateway, and keeps the
-- earlier ones as the gateway's history, within the same bound as the versions. HASH names the row
-- by what it holds. PROJECT_ID names the project an apply scoped to one was for, and PROJECT_REVERT
-- marks the row a project's rollback wrote. A gateway declared in a file has no GATEWAY row, so there
-- is no foreign key.
CREATE TABLE "GATEWAY_MASTER" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID VARCHAR(36) PRIMARY KEY,
    GATEWAY_ID VARCHAR(36) NOT NULL,
    SEQ INTEGER NOT NULL,
    HASH VARCHAR(64) NOT NULL,
    RESOURCES TEXT NOT NULL,
    MANIFEST TEXT NOT NULL,
    CREATED_AT TEXT DEFAULT (datetime('now')),
    CREATED_BY VARCHAR(255),
    PROJECT_ID VARCHAR(36),
    PROJECT_REVERT BOOLEAN NOT NULL DEFAULT FALSE,
    UNIQUE (DEPLOYMENT_ID, GATEWAY_ID, SEQ)
);

-- Table capturing the resource-sharing graph. Generic across resource types: a policy is one
-- organization unit's standing decision about one resource, and there is exactly one per
-- (resource, initiating OU) so that an edit has a single well-defined subject.
--
-- SECTIONS says which sections the policy states, in which mode, and what each one excludes, as one
-- document keyed by section: {"childUnits": {"mode": "all", "excludedOuIds": ["<ou id>"]}}. The
-- organization units a section names one by one are rows of RESOURCE_SHARING_POLICY_UNIT.
CREATE TABLE "RESOURCE_SHARING_POLICY" (
    DEPLOYMENT_ID    VARCHAR(255) NOT NULL,
    ID               VARCHAR(36) NOT NULL,
    RESOURCE_TYPE    VARCHAR(64) NOT NULL,
    RESOURCE_ID      VARCHAR(36) NOT NULL,
    OWNING_OU_ID     VARCHAR(36) NOT NULL,
    INITIATING_OU_ID VARCHAR(36) NOT NULL,
    POLICY_STAGE     VARCHAR(16) NOT NULL CHECK (POLICY_STAGE IN ('share', 'reshare')),
    PARENT_POLICY_ID VARCHAR(36),
    SECTIONS         TEXT NOT NULL,
    VERSION          INTEGER NOT NULL DEFAULT 1,
    CREATED_AT       TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    UPDATED_AT       TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (DEPLOYMENT_ID, ID),
    UNIQUE (DEPLOYMENT_ID, RESOURCE_TYPE, RESOURCE_ID, INITIATING_OU_ID)
);

CREATE INDEX idx_rsp_parent ON "RESOURCE_SHARING_POLICY" (DEPLOYMENT_ID, PARENT_POLICY_ID);

-- The organization units a policy names one by one: the direct children of a 'selected' child-units
-- decision, and the roots of a 'selected' other-tree-roots decision. A blanket decision names none,
-- so it has no rows here. A unit is named once per policy, and only a child unit may carry the
-- resource on beneath itself.
CREATE TABLE "RESOURCE_SHARING_POLICY_UNIT" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    POLICY_ID     VARCHAR(36) NOT NULL,
    SECTION       VARCHAR(16) NOT NULL CHECK (SECTION IN ('childUnits', 'otherTreeRoots')),
    OU_ID         VARCHAR(36) NOT NULL,
    REACH         VARCHAR(16) NOT NULL CHECK (REACH IN ('unit', 'subtree')),
    PRIMARY KEY (DEPLOYMENT_ID, POLICY_ID, OU_ID),
    FOREIGN KEY (DEPLOYMENT_ID, POLICY_ID)
        REFERENCES "RESOURCE_SHARING_POLICY" (DEPLOYMENT_ID, ID) ON DELETE CASCADE,
    CHECK (SECTION = 'childUnits' OR REACH = 'unit')
);

CREATE INDEX idx_rspu_ou ON "RESOURCE_SHARING_POLICY_UNIT" (DEPLOYMENT_ID, OU_ID);

-- What a policy says the units it reaches may do with one field. A blanket decision carries one set
-- of rules for everything it reaches, stored with a null OU_ID; a unit named one by one carries its
-- own, stored against that unit.
CREATE TABLE "RESOURCE_SHARING_POLICY_OVERLAY_RULE" (
    DEPLOYMENT_ID       VARCHAR(255) NOT NULL,
    ID                  VARCHAR(36) NOT NULL,
    POLICY_ID           VARCHAR(36) NOT NULL,
    SECTION             VARCHAR(16) NOT NULL CHECK (SECTION IN ('allUnits', 'childUnits', 'otherTreeRoots')),
    OU_ID               VARCHAR(36),
    FIELD_KEY           VARCHAR(255) NOT NULL,
    RESOLVED            TEXT NOT NULL,
    REQUESTED           TEXT NOT NULL,
    PRIMARY KEY (DEPLOYMENT_ID, ID),
    FOREIGN KEY (DEPLOYMENT_ID, POLICY_ID)
        REFERENCES "RESOURCE_SHARING_POLICY" (DEPLOYMENT_ID, ID) ON DELETE CASCADE,
    UNIQUE (DEPLOYMENT_ID, POLICY_ID, SECTION, OU_ID, FIELD_KEY)
);

CREATE INDEX idx_rspor_policy ON "RESOURCE_SHARING_POLICY_OVERLAY_RULE" (DEPLOYMENT_ID, POLICY_ID);

-- The UNIQUE above leaves a blanket decision's rules unconstrained: their OU_ID is NULL, and both
-- engines count NULLs as distinct, so one decision could hold the same field twice.
CREATE UNIQUE INDEX idx_rspor_blanket_once
    ON "RESOURCE_SHARING_POLICY_OVERLAY_RULE" (DEPLOYMENT_ID, POLICY_ID, SECTION, FIELD_KEY)
    WHERE OU_ID IS NULL;

-- A target organization unit's own value for one templated field of a shared resource.
CREATE TABLE "RESOURCE_OVERLAY_VALUE" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    RESOURCE_TYPE VARCHAR(64) NOT NULL,
    RESOURCE_ID   VARCHAR(36) NOT NULL,
    OU_ID         VARCHAR(36) NOT NULL,
    FIELD_KEY     VARCHAR(255) NOT NULL,
    VALUE         TEXT NOT NULL,
    CREATED_AT    TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    UPDATED_AT    TIMESTAMP DEFAULT CURRENT_TIMESTAMP,
    PRIMARY KEY (DEPLOYMENT_ID, RESOURCE_TYPE, RESOURCE_ID, OU_ID, FIELD_KEY)
);

CREATE INDEX idx_resource_overlay_value_ou ON "RESOURCE_OVERLAY_VALUE" (DEPLOYMENT_ID, RESOURCE_TYPE, OU_ID);

-- Table to store notification templates. Content is a single JSON document so a new channel can
-- introduce its own content fields without a schema migration; the per-channel shape is validated at
-- the service layer. HANDLE is the immutable, unique reference for a template within a channel and is
-- unique per channel within a deployment; DISPLAY_NAME is the human-readable label.
CREATE TABLE "NOTIFICATION_TEMPLATE" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    ID            VARCHAR(36)  NOT NULL,
    CHANNEL       VARCHAR(16)  NOT NULL,
    HANDLE        VARCHAR(255) NOT NULL,
    OU_ID         VARCHAR(36)  NOT NULL,
    PROJECT_ID    VARCHAR(36),
    DISPLAY_NAME  VARCHAR(255) NOT NULL,
    DESCRIPTION   VARCHAR(512),
    CONTENT       TEXT         NOT NULL,
    DESIGN        TEXT         NOT NULL DEFAULT '{}',
    CREATED_AT    TEXT         DEFAULT (datetime('now')),
    UPDATED_AT    TEXT         DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, ID),
    UNIQUE (DEPLOYMENT_ID, CHANNEL, HANDLE)
);

-- Composite index for listing the notification templates of a project
CREATE INDEX idx_notification_template_project ON "NOTIFICATION_TEMPLATE" (DEPLOYMENT_ID, PROJECT_ID);

-- What a control plane deployed to this data plane, through the managed import. A resource named
-- here is read only on the data plane: only a later managed import changes or removes it. PART is
-- empty for the resource itself; for an entry of a resource that is owned one by one, such as a
-- group's member or a role's assignment, PART names the collection and PART_KEY the entry. A
-- resource or entry created on the data plane has no row and stays editable.
CREATE TABLE "MANAGED_RESOURCE" (
    DEPLOYMENT_ID VARCHAR(255) NOT NULL,
    RESOURCE_TYPE VARCHAR(64)  NOT NULL,
    RESOURCE_ID   VARCHAR(255) NOT NULL,
    PART          VARCHAR(64)  NOT NULL DEFAULT '',
    PART_KEY      VARCHAR(512) NOT NULL DEFAULT '',
    MARKED_AT     TEXT         DEFAULT (datetime('now')),
    PRIMARY KEY (DEPLOYMENT_ID, RESOURCE_ID, RESOURCE_TYPE, PART, PART_KEY)
);
