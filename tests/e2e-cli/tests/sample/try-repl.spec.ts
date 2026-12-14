// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

/**
 * The try-outs as a user starts them: from inside a running REPL, through the first-run picker
 * and the /try-agentid slash command.
 *
 * `try-wayfinder.spec.ts` runs the same sample runner as a one-shot command, which cannot catch
 * what only happens with a live REPL around it. The REPL has been polling the server's readiness
 * endpoint before the try-out stops that server, so anything the REPL holds against the port is in
 * play. #7297 was exactly that: the port lookup also matched the REPL's own kept-alive probe
 * connections, the CLI sent itself SIGTERM at "Stopping ThunderID...", and quit with exit code 0
 * and no error. Each case here therefore asserts the REPL is still alive after the sample is up.
 *
 * Destructive like the rest of this project: a try-out rewrites the install's resources and
 * restarts the server.
 */

import { test, expect } from "../../fixtures/cli";
import { CliSession, Keys, sleep } from "../../utils/cli-session";
import { WayfinderPage, WAYFINDER_URL } from "../../pages/wayfinder.page";
import { SAMPLE_PORTS, stopSampleServices } from "../../utils/sample-ports";
import { isPortAccepting, waitForReady } from "../../utils/ports";
import { Timeouts } from "../../constants/timeouts";

/** Seeded in the sample bundle's thunderid-config.yaml, password equal to the username. */
const SEEDED_USER = "john.doe";

/**
 * Long enough for the REPL to probe the server a few times before the try-out stops it. The
 * steady poll is every 5 seconds, so this spans more than one, which is what left connections
 * open in #7297.
 */
const PROBE_SETTLE = 12_000;

/**
 * The step after stopping the server, which a REPL that signaled itself never reaches. Checked
 * here so a regression fails in seconds rather than at the end of the sample budget.
 */
async function expectSurvivedStop(session: CliSession): Promise<void> {
  await session.expect("Writing wayfinder resources", Timeouts.SHORT);
}

test.describe.serial("try-outs from the REPL", () => {
  // The CLI prompts before stopping anything holding the sample's fixed ports. Clear them so that
  // overlay cannot stand between the try-out and the assertions. Only the sample's ports: the
  // server belongs to the repl fixture, which frees it on teardown.
  test.beforeEach(async () => {
    await stopSampleServices();
  });

  test.afterEach(async () => {
    await stopSampleServices();
  });

  test("the onboarding picker launches the web application and a seeded user can sign in", async ({ repl, page }) => {
    test.setTimeout(Timeouts.SAMPLE_TEST);
    const { session, port } = repl;

    // The picker only renders once the REPL itself reports ready, which is also when its health
    // probes have started.
    await session.expect("Secured Web Application");
    await sleep(PROBE_SETTLE);

    session.reset();
    // The first item is the web application; Enter selects it.
    await session.send(Keys.ENTER);

    await session.expect("Stopping ThunderID", Timeouts.SHORT);
    await expectSurvivedStop(session);
    await session.expect("wayfinder is live at", Timeouts.SAMPLE);
    expect(session.hasExited, `the REPL should survive the try-out\n\n${session.tail()}`).toBe(false);
    expect(session.output, "the summary should point at the sample's fixed origin").toContain(WAYFINDER_URL);
    // The REPL follows a launch with the walkthrough, which a one-shot `try` never shows.
    await session.expect("Sign-In");

    expect(await waitForReady(port, Timeouts.SHORT), "the server should be back up").toBe(true);

    const wayfinder = new WayfinderPage(page);
    await wayfinder.goto();
    await wayfinder.signIn(SEEDED_USER, SEEDED_USER);
    await wayfinder.expectSignedIn();

    // Still answering commands, not just a process that has not been reaped yet.
    await session.runSlash("/status");
    await session.expect("ThunderID is running at");
  });

  test("/try-agentid asks for the LLM settings and starts the agent", async ({ repl }) => {
    test.setTimeout(Timeouts.SAMPLE_TEST);
    const { session, port } = repl;

    await sleep(PROBE_SETTLE);
    await session.runSlash("/try-agentid");

    // The provider list picker: Enter takes the first choice.
    await session.expect("LLM provider for the AI concierge");
    await session.send(Keys.ENTER);

    // Nothing here calls the model, so a placeholder key is enough to start the agent.
    await session.expect("API key");
    await session.send("e2e-placeholder-key", Keys.ENTER);

    await session.expect("Stopping ThunderID", Timeouts.SHORT);
    await expectSurvivedStop(session);
    await session.expect("wayfinder is live at", Timeouts.SAMPLE);
    expect(session.hasExited, `the REPL should survive the try-out\n\n${session.tail()}`).toBe(false);

    expect(await waitForReady(port, Timeouts.SHORT), "the server should be back up").toBe(true);
    expect(await isPortAccepting(SAMPLE_PORTS.AI_AGENT), "the AI agent should be listening").toBe(true);

    await session.runSlash("/status");
    await session.expect("ThunderID is running at");
  });
});
