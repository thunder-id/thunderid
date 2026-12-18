// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * Organization Sign-in Setup
 *
 * What a sign-in to an organization unit through the Gate needs: a parent unit with organizations beneath it, a user
 * type the parent owns, users, flows from the shipped B2B templates and an OAuth client with a server of its own to be
 * called back on. Each removal goes on the test's teardown, which runs newest first. `signedInClaims` redeems the code
 * the client is called back with, to read the organization unit the sign-in landed in.
 */

import type { APIRequestContext } from "@playwright/test";
import { serverUrl } from "../api-request";
import { ApplicationsApi } from "../applications-api";
import { templateNodes } from "../flow-templates";
import { FlowsApi, type ApiFlow } from "../flows-api";
import { MockOAuthClient } from "../mock-oauth-client";
import { OrganizationUnitsApi, type ApiOrganizationUnit } from "../organization-units-api";
import { RolesApi } from "../roles-api";
import { SharingPoliciesApi } from "../sharing-policies-api";
import type { TeardownList } from "../teardown";
import { TestDataFactory } from "../test-data";
import { UserTypesApi } from "../user-types-api";
import { UsersApi, type ApiUser } from "../users-api";

export type OrganizationClient = {
  id: string;
  clientId: string;
  clientSecret: string;
  redirectUri: string;
  /** The application's home, where a finished sign-up goes. */
  url: string;
};

export type OrganizationUser = { id: string; username: string; password: string };

export class OrganizationSignInSetup {
  private readonly units: OrganizationUnitsApi;
  private readonly userTypes: UserTypesApi;
  private readonly users: UsersApi;
  private readonly flows: FlowsApi;
  private readonly applications: ApplicationsApi;
  private readonly sharing: SharingPoliciesApi;
  private readonly roles: RolesApi;

  constructor(
    request: APIRequestContext,
    private readonly teardown: TeardownList
  ) {
    this.units = new OrganizationUnitsApi(request);
    this.userTypes = new UserTypesApi(request);
    this.users = new UsersApi(request);
    this.flows = new FlowsApi(request);
    this.applications = new ApplicationsApi(request);
    this.sharing = new SharingPoliciesApi(request);
    this.roles = new RolesApi(request);
  }

  /** A uniquely named unit under `parent`, or under the default unit when none is given. */
  async unit(parent?: string): Promise<ApiOrganizationUnit> {
    const parentId = parent ?? (await this.units.getByPath("default")).id;
    const handle = TestDataFactory.generateUniqueId("e2e-org");
    const unit = await this.units.create(handle, `E2E organization ${handle}`, parentId);
    this.teardown.add(`organization unit ${unit.id}`, () => this.units.deleteById(unit.id));
    return unit;
  }

  /** A user type `ouId` owns, open to self sign-up, returned by its handle. */
  async userType(ouId: string): Promise<string> {
    const handle = TestDataFactory.generateUniqueId("e2e-member");
    const type = await this.userTypes.create({
      handle,
      displayName: handle,
      ouId,
      allowSelfRegistration: true,
      schema: {
        username: { type: "string", unique: true },
        password: { type: "string", credential: true },
        email: { type: "string" },
      },
    });
    this.teardown.add(`user type ${type.id}`, () => this.userTypes.deleteById(type.id));
    return handle;
  }

  /** A user of `type` that `ouId` owns, shared into the units in `sharedInto`. */
  async user(type: string, ouId: string, sharedInto: string[] = []): Promise<OrganizationUser> {
    const { username, email, password } = TestDataFactory.createUser();
    const user = await this.users.createUser({ username, email, password }, type, ouId);
    this.teardown.add(`user ${user.id}`, () => this.users.deleteById(user.id));
    if (sharedInto.length > 0) {
      await this.users.share(user.id, {
        childUnits: { mode: "selected", units: sharedInto.map(id => ({ ouId: id, reach: "unit" })) },
      });
    }
    return { id: user.id, username, password };
  }

  /** A flow `ouId` owns, made from the shipped template with `properties` filled in. */
  async flowFromTemplate(
    type: string,
    flowType: string,
    ouId: string,
    properties: Record<string, Record<string, unknown>>
  ): Promise<ApiFlow> {
    const handle = TestDataFactory.generateUniqueId("e2e-flow");
    const nodes = templateNodes(type, flowType, properties);
    const flow = await this.flows.create({ handle, name: handle, flowType, ouId, nodes });
    this.teardown.add(`flow ${flow.id}`, () => this.flows.deleteById(flow.id));
    return flow;
  }

  /** The enterprise SSO sign-in template, owned by `parent` and choosing among the organizations directly beneath it. */
  async signInFlow(parent: string): Promise<ApiFlow> {
    return this.flowFromTemplate("BASIC_ENTERPRISE_SSO", "AUTHENTICATION", parent, {
      resolve_organization: { parentOuId: parent },
      resolve_user_organization: { parentOuId: parent },
    });
  }

  /** A new parent unit with a user type of its own and a client signing its users in with the enterprise SSO template. */
  async parentClient(): Promise<{ parent: ApiOrganizationUnit; userType: string; client: OrganizationClient }> {
    const parent = await this.unit();
    const userType = await this.userType(parent.id);
    const flow = await this.signInFlow(parent.id);
    const client = await this.client(parent.id, userType, flow.id);
    return { parent, userType, client };
  }

  /**
   * A new parent unit whose client signs users up with the organization sign-up template `template`, which gives each
   * new organization's user a role the parent shares with every organization beneath it.
   */
  async signUpClient(
    template: string
  ): Promise<{ parent: ApiOrganizationUnit; roleId: string; client: OrganizationClient }> {
    const parent = await this.unit();
    const userType = await this.userType(parent.id);
    const role = await this.roles.create(TestDataFactory.generateUniqueId("e2e-org-admin"), parent.id, []);
    this.teardown.add(`role ${role.id}`, () => this.roles.deleteById(role.id));
    await this.sharing.share(`/roles/${role.id}`, {
      childUnits: { mode: "all", overlayRules: { assignments: { editable: true } } },
    });
    const signIn = await this.signInFlow(parent.id);
    const signUp = await this.flowFromTemplate(template, "REGISTRATION", parent.id, {
      assign_roles: { roles: role.id },
    });
    const client = await this.client(parent.id, userType, signIn.id, signUp.id);
    await this.shareClient(client, "all");
    return { parent, roleId: role.id, client };
  }

  /**
   * A fresh account and organization handle for a sign-up beneath `parent`. What the sign-up creates with them goes on
   * the teardown now, so a sign-up that fails part way leaves nothing behind.
   */
  signUpDetails(parent: ApiOrganizationUnit): { username: string; password: string; handle: string } {
    const { username, password } = TestDataFactory.createUser();
    const handle = TestDataFactory.generateUniqueId("e2e-signup");
    this.teardown.add(`organization unit ${handle}`, async () => {
      const organization = await this.units.getByPath(`default/${parent.handle}/${handle}`).catch((error: Error) => {
        if (error.message.includes("failed (404)")) {
          return undefined;
        }
        throw error;
      });
      return organization === undefined || this.units.deleteById(organization.id);
    });
    this.teardown.add(`user ${username}`, () => this.users.deleteByUsername(username).then(() => true));
    return { username, password, handle };
  }

  /** The organization a sign-up created beneath `parent` with `handle`, and the user it created as `username`. */
  async signedUp(
    parent: ApiOrganizationUnit,
    handle: string,
    username: string
  ): Promise<{ organization: ApiOrganizationUnit; user: ApiUser }> {
    const organization = await this.units.getByPath(`default/${parent.handle}/${handle}`);
    const [user] = await this.users.findBy("username", username);
    return { organization, user };
  }

  /**
   * An OAuth client `ouId` owns, signing users of `userType` in with `authFlowId` and up with `registrationFlowId` when
   * one is given. Its access tokens name the organization unit signed in to, and its server answers on a free port.
   */
  async client(
    ouId: string,
    userType: string,
    authFlowId: string,
    registrationFlowId?: string
  ): Promise<OrganizationClient> {
    const server = new MockOAuthClient(0);
    await server.start();
    this.teardown.add("OAuth client server", () => server.stop().then(() => true));
    const clientId = TestDataFactory.generateUniqueId("e2e-org-client");
    const clientSecret = `${clientId}-secret`;
    const redirectUri = `${server.getURL()}/callback`;
    const url = `${server.getURL()}/home`;
    const app = await this.applications.create({
      name: clientId,
      type: "fullstack",
      ouId,
      url,
      authFlowId,
      ...(registrationFlowId ? { registrationFlowId, isRegistrationFlowEnabled: true } : {}),
      allowedUserTypes: [userType],
      inboundAuthConfig: [
        {
          type: "oauth2",
          config: {
            clientId,
            clientSecret,
            redirectUris: [redirectUri],
            grantTypes: ["authorization_code"],
            responseTypes: ["code"],
            tokenEndpointAuthMethod: "client_secret_basic",
            token: { accessToken: { userConfig: { attributes: ["ouId", "ouHandle"] } } },
          },
        },
      ],
    });
    this.teardown.add(`application ${app.id}`, () => this.applications.deleteById(app.id));
    return { id: app.id, clientId, clientSecret, redirectUri, url };
  }

  /** Share the client with the units in `units`, or with every unit beneath its own. */
  async shareClient(client: OrganizationClient, units: string[] | "all"): Promise<void> {
    await this.sharing.share(`/applications/${client.id}`, {
      childUnits:
        units === "all" ? { mode: "all" } : { mode: "selected", units: units.map(ouId => ({ ouId, reach: "unit" })) },
    });
  }
}

/** The authorization request that signs a user in to `client`, bounded to `ouId` when one is given. */
export function authorizeUrl(client: OrganizationClient, ouId?: string): string {
  const query = new URLSearchParams({
    client_id: client.clientId,
    redirect_uri: client.redirectUri,
    response_type: "code",
    scope: "openid",
    state: TestDataFactory.generateUniqueId("state"),
  });
  return `${serverUrl}${ouId ? `/ou/${ouId}` : ""}/oauth2/authorize?${query}`;
}

/** Redeem the code `client` was called back with, and return the claims of the access token it gets. */
export async function signedInClaims(
  request: APIRequestContext,
  client: OrganizationClient,
  code: string
): Promise<Record<string, unknown>> {
  const response = await request.post(`${serverUrl}/oauth2/token`, {
    form: { grant_type: "authorization_code", code, redirect_uri: client.redirectUri },
    headers: {
      Authorization: `Basic ${Buffer.from(`${client.clientId}:${client.clientSecret}`).toString("base64")}`,
    },
    ignoreHTTPSErrors: true,
  });
  if (!response.ok()) {
    throw new Error(`Redeeming the code failed (${response.status()}): ${await response.text()}`);
  }
  const { access_token: accessToken } = (await response.json()) as { access_token: string };
  return JSON.parse(Buffer.from(accessToken.split(".")[1], "base64url").toString("utf8")) as Record<string, unknown>;
}
