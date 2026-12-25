// Copyright 2026 The ThunderID Authors
// SPDX-License-Identifier: Apache-2.0

package importer

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/suite"
	"gopkg.in/yaml.v3"

	"github.com/thunder-id/thunderid/internal/flow/common"
	flowmgt "github.com/thunder-id/thunderid/internal/flow/mgt"
	tidcommon "github.com/thunder-id/thunderid/pkg/thunderidengine/common"
	"github.com/thunder-id/thunderid/pkg/thunderidengine/providers"
)

// allFlowTypes lists every flow type, so the tests follow flowTypesCheckedAgainstCalls when it changes.
var allFlowTypes = []providers.FlowType{
	providers.FlowTypeAuthentication, providers.FlowTypeRegistration, providers.FlowTypeUserOnboarding,
	providers.FlowTypeSelf, providers.FlowTypeAdminInitiated, providers.FlowTypeRecovery, providers.FlowTypeSignOut,
	providers.FlowTypeAdministration, providers.FlowTypeInvitation, providers.FlowTypeSystem,
	providers.FlowTypeDeviceGrant,
}

const (
	checkedType = string(providers.FlowTypeDeviceGrant)
	loginType   = string(providers.FlowTypeAuthentication)
)

type FlowOrderTestSuite struct {
	suite.Suite
}

func TestFlowOrderTestSuite(t *testing.T) {
	suite.Run(t, new(FlowOrderTestSuite))
}

// flowOfType parses a flow document with one CALL node per target.
func (s *FlowOrderTestSuite) flowOfType(flowType, id string, calls ...string) parsedDocument {
	var b strings.Builder
	b.WriteString("resource_type: flow\n")
	if id != "" {
		fmt.Fprintf(&b, "id: %s\n", id)
	}
	fmt.Fprintf(&b, "handle: flow-%s\nname: Flow %s\nflowType: %s\nnodes:\n", id, id, flowType)
	b.WriteString("- id: start\n  type: START\n  onSuccess: end\n")
	for i, target := range calls {
		fmt.Fprintf(&b, "- id: call_%d\n  type: CALL\n  flow:\n    ref: %s\n  onSuccess: end\n", i, target)
	}
	b.WriteString("- id: end\n  type: END\n")
	return s.parseOne(b.String())
}

func (s *FlowOrderTestSuite) checkedFlow(id string, calls ...string) parsedDocument {
	return s.flowOfType(checkedType, id, calls...)
}

func (s *FlowOrderTestSuite) loginFlow(id string, calls ...string) parsedDocument {
	return s.flowOfType(loginType, id, calls...)
}

func (s *FlowOrderTestSuite) parseOne(content string) parsedDocument {
	docs, err := parseDocuments(content)
	s.Require().NoError(err)
	s.Require().Len(docs, 1)
	return docs[0]
}

func (s *FlowOrderTestSuite) idsOf(docs []parsedDocument) []string {
	ids := make([]string, 0, len(docs))
	for _, doc := range docs {
		ids = append(ids, headOf(doc).ID)
	}
	return ids
}

// orderedDocs returns docs in the order the importer processes them, taking their order as the order of arrival.
func (s *FlowOrderTestSuite) orderedDocs(docs ...parsedDocument) []parsedDocument {
	arrived := slices.Clone(docs)
	for i := range arrived {
		arrived[i].Sequence = i
	}
	return orderDocumentsByDependencies(arrived)
}

func (s *FlowOrderTestSuite) orderedIDs(docs ...parsedDocument) []string {
	return s.idsOf(s.orderedDocs(docs...))
}

func (s *FlowOrderTestSuite) TestCheckedFlowFollowsTheFlowsItCalls() {
	for name, tc := range map[string]struct {
		arrival []parsedDocument
		want    []string
	}{
		"arrives ahead of the flow it calls": {
			[]parsedDocument{s.checkedFlow("device", "login"), s.loginFlow("login"), s.loginFlow("other")},
			[]string{"login", "device", "other"},
		},
		"calls several flows and follows the one that arrives last": {
			[]parsedDocument{
				s.checkedFlow("d", "p", "q"), s.loginFlow("p"), s.loginFlow("x"), s.loginFlow("q"), s.loginFlow("y"),
			},
			[]string{"p", "x", "q", "d", "y"},
		},
		"the flow that arrives last is not the last CALL node": {
			[]parsedDocument{
				s.checkedFlow("d", "p", "q"), s.loginFlow("x"), s.loginFlow("q"), s.loginFlow("y"), s.loginFlow("p"),
			},
			[]string{"x", "q", "y", "p", "d"},
		},
		"the same, with the CALL nodes in the other order": {
			[]parsedDocument{
				s.checkedFlow("d", "q", "p"), s.loginFlow("x"), s.loginFlow("q"), s.loginFlow("y"), s.loginFlow("p"),
			},
			[]string{"x", "q", "y", "p", "d"},
		},
		"two flows call the same flow": {
			[]parsedDocument{s.checkedFlow("d1", "a"), s.checkedFlow("d2", "a"), s.loginFlow("a"), s.loginFlow("x")},
			[]string{"a", "d1", "d2", "x"},
		},
		"calls a sign-up flow": {
			[]parsedDocument{
				s.checkedFlow("d", "signup"), s.flowOfType("REGISTRATION", "signup"), s.loginFlow("x"),
			},
			[]string{"signup", "d", "x"},
		},
		"already after what it calls": {
			[]parsedDocument{s.loginFlow("a"), s.checkedFlow("d", "a"), s.loginFlow("x")},
			[]string{"a", "d", "x"},
		},
	} {
		s.Run(name, func() {
			s.Equal(tc.want, s.orderedIDs(tc.arrival...))
		})
	}
}

func (s *FlowOrderTestSuite) TestOtherFlowTypesAreLeftAsTheyArrive() {
	for _, flowType := range allFlowTypes {
		if checkedAgainstCalls(string(flowType)) {
			continue
		}
		s.Equal([]string{"caller", "callee"},
			s.orderedIDs(s.flowOfType(string(flowType), "caller", "callee"), s.loginFlow("callee")), flowType)
	}

	for _, checked := range flowTypesCheckedAgainstCalls {
		for _, calledType := range allFlowTypes {
			s.Equal([]string{"callee", "caller"}, s.orderedIDs(
				s.flowOfType(string(checked), "caller", "callee"), s.flowOfType(string(calledType), "callee")),
				"%s calling %s", checked, calledType)
		}
	}

	login := func() parsedDocument { return s.flowOfType("AUTHENTICATION", "login", "registration") }
	registration := func() parsedDocument { return s.flowOfType("REGISTRATION", "registration", "login") }
	s.Equal([]string{"login", "registration"}, s.orderedIDs(login(), registration()))
	s.Equal([]string{"registration", "login"}, s.orderedIDs(registration(), login()))

	s.Equal([]string{"login", "device"},
		s.orderedIDs(s.checkedFlow("device", "login"), s.loginFlow("login", "device")))
	s.Equal([]string{"login", "device"},
		s.orderedIDs(s.loginFlow("login", "device"), s.checkedFlow("device", "login")))
}

func (s *FlowOrderTestSuite) TestFlowsThatActForTheirCallerComeFirst() {
	admin := s.flowOfType("ADMINISTRATION", "admin", "login")
	onboarding := s.flowOfType("USER_ONBOARDING", "onboarding", "admin")
	login := s.loginFlow("login", "admin")

	s.Equal([]string{"admin", "login"}, s.orderedIDs(login, admin))
	s.Equal([]string{"admin", "login"}, s.orderedIDs(admin, login))
	s.Equal([]string{"onboarding", "admin", "login", "device"},
		s.orderedIDs(s.checkedFlow("device", "login"), onboarding, login, admin),
		"they keep their arrival order, and the flows checked against their calls still follow them")
}

func (s *FlowOrderTestSuite) TestCheckedFlowsThatCallEachOther() {
	s.Equal([]string{"d2", "d1"}, s.orderedIDs(s.checkedFlow("d1", "d2"), s.checkedFlow("d2")))
	s.Equal([]string{"p", "d2", "d1"},
		s.orderedIDs(s.checkedFlow("d1", "d2"), s.checkedFlow("d2", "p"), s.loginFlow("p")))
	s.Equal([]string{"l", "x", "c", "d"}, s.orderedIDs(
		s.checkedFlow("d", "c", "l"), s.checkedFlow("c", "x"), s.loginFlow("l"), s.loginFlow("x")))

	s.Equal([]string{"x", "d1", "d2"},
		s.orderedIDs(s.checkedFlow("d1", "d2"), s.checkedFlow("d2", "d1"), s.loginFlow("x")))
}

func (s *FlowOrderTestSuite) TestOnlyTheFlowsOfTheRequestAreLookedAt() {
	s.Equal([]string{"a", "b", "c"}, s.orderedIDs(
		s.checkedFlow("a", "already-stored"), s.checkedFlow("b", "nowhere"), s.loginFlow("c")))

	s.Equal([]string{"c", "s"}, s.orderedIDs(s.checkedFlow("s", "s", "c", "c"), s.loginFlow("c")))
	s.Equal([]string{"s", "x"}, s.orderedIDs(s.checkedFlow("s", "s"), s.loginFlow("x")))
	s.Equal([]string{"caller", "abc"}, s.orderedIDs(s.checkedFlow("caller", "ABC"), s.loginFlow("abc")))

	broken := s.parseOne("resource_type: flow\nid: broken\nnodes: not-a-list\n")
	s.Equal([]string{"broken", "b", "a"}, s.orderedIDs(s.checkedFlow("a", "b"), broken, s.loginFlow("b")))
}

func (s *FlowOrderTestSuite) TestFlowsWithoutAnID() {
	callsLogin := s.parseOne("resource_type: flow\nhandle: no-id\nflowType: DEVICE_GRANT\n" +
		"nodes:\n- id: call\n  type: CALL\n  flow:\n    ref: login\n")
	s.Equal([]string{"login", ""}, s.orderedIDs(callsLogin, s.loginFlow("login")),
		"a checked flow with no id still follows the flow it calls")

	nameless := s.parseOne("resource_type: flow\nhandle: nameless\nflowType: AUTHENTICATION\nnodes: []\n")
	s.Equal([]string{"device", ""}, s.orderedIDs(s.checkedFlow("device", "nameless"), nameless),
		"a flow with no id cannot be named by a CALL node, so nothing waits for it")
}

func (s *FlowOrderTestSuite) TestOtherResourceTypesKeepTheirOrderAndTheInputIsNotChanged() {
	docs := []parsedDocument{
		s.parseOne("resource_type: application\nid: app\nname: App\n"),
		s.checkedFlow("device", "login"),
		s.parseOne("resource_type: role\nid: role\nname: Role\n"),
		s.loginFlow("login"),
		s.parseOne("resource_type: user\nid: user\ntype: person\n"),
	}
	before := s.idsOf(docs)

	s.Equal([]string{"role", "login", "device", "app", "user"}, s.orderedIDs(docs...))
	s.Equal(before, s.idsOf(docs))
}

func (s *FlowOrderTestSuite) TestShippedFlowsOnlyMoveTheDeviceGrantFlow() {
	shipped := func() []parsedDocument {
		return []parsedDocument{
			s.flowOfType("USER_ONBOARDING", "default-onboarding"),
			s.flowOfType("AUTHENTICATION", "default-login", "default-recovery", "default-registration"),
			s.flowOfType("AUTHENTICATION", "personal-agent-login"),
			s.flowOfType("REGISTRATION", "personal-registration", "personal-agent-login"),
			s.flowOfType("AUTHENTICATION", "console-login", "console-recovery", "console-registration"),
			s.flowOfType("RECOVERY", "console-recovery", "console-login"),
			s.flowOfType("SIGNOUT", "default-signout"),
			s.flowOfType("RECOVERY", "default-recovery", "default-login"),
			s.flowOfType("REGISTRATION", "default-registration", "default-login"),
			s.flowOfType("REGISTRATION", "console-registration", "console-login"),
			s.checkedFlow("default-device", "default-login"),
		}
	}

	asShipped := shipped()
	s.Equal(s.idsOf(asShipped), s.orderedIDs(shipped()...))

	// A control plane sends the newest flow first, which is the device flow.
	ahead := shipped()
	device := ahead[len(ahead)-1]
	s.Equal([]string{
		"default-onboarding", "default-login", "default-device", "personal-agent-login", "personal-registration",
		"console-login", "console-recovery", "default-signout", "default-recovery", "default-registration",
		"console-registration"}, s.orderedIDs(append([]parsedDocument{device}, ahead[:len(ahead)-1]...)...))
}

// TestEveryArrivalOrderGivesAValidOrder orders the same flows in every order they can arrive in and checks what
// has to hold for all of them.
func (s *FlowOrderTestSuite) TestEveryArrivalOrderGivesAValidOrder() {
	flows := map[string]parsedDocument{
		"d1": s.checkedFlow("d1", "a", "b"),
		"d2": s.checkedFlow("d2", "d1", "c"),
		"e":  s.checkedFlow("e", "not-in-the-request"),
		"a":  s.loginFlow("a", "d1", "b"),
		"b":  s.flowOfType("REGISTRATION", "b", "a"),
		"c":  s.loginFlow("c"),
		"x":  s.flowOfType("SIGNOUT", "x"),
	}
	ids := []string{"d1", "d2", "e", "a", "b", "c", "x"}
	mustFollow := map[string][]string{"d1": {"a", "b"}, "d2": {"d1", "c"}}
	unchecked := []string{"a", "b", "c", "x"}

	permutations := s.permutationsOf(ids)
	s.Require().Len(permutations, 5040)
	for _, arrival := range permutations {
		docs := make([]parsedDocument, 0, len(arrival))
		for _, id := range arrival {
			docs = append(docs, flows[id])
		}
		ordered := s.orderedIDs(docs...)

		s.ElementsMatch(arrival, ordered, "nothing is lost or repeated: %v", arrival)
		for checked, callees := range mustFollow {
			for _, callee := range callees {
				s.Less(slices.Index(ordered, callee), slices.Index(ordered, checked),
					"%s follows %s: arrival %v gave %v", checked, callee, arrival, ordered)
			}
		}
		s.Equal(s.only(arrival, unchecked), s.only(ordered, unchecked),
			"flows that are not checked keep their order: arrival %v gave %v", arrival, ordered)

		again := make([]parsedDocument, 0, len(ordered))
		for _, id := range ordered {
			again = append(again, flows[id])
		}
		s.Equal(ordered, s.orderedIDs(again...), "ordering twice is ordering once: arrival %v", arrival)

		if s.alreadyInOrder(arrival, mustFollow) {
			s.Equal(arrival, ordered, "an order that needs no change is kept: %v", arrival)
		}
	}
}

// only returns the entries of ids that are in keep, in their order.
func (s *FlowOrderTestSuite) only(ids, keep []string) []string {
	var kept []string
	for _, id := range ids {
		if slices.Contains(keep, id) {
			kept = append(kept, id)
		}
	}
	return kept
}

// alreadyInOrder reports whether every flow in mustFollow comes after the flows it has to follow in order.
func (s *FlowOrderTestSuite) alreadyInOrder(order []string, mustFollow map[string][]string) bool {
	for checked, callees := range mustFollow {
		for _, callee := range callees {
			if slices.Index(order, callee) > slices.Index(order, checked) {
				return false
			}
		}
	}
	return true
}

// permutationsOf returns every order the ids can be in.
func (s *FlowOrderTestSuite) permutationsOf(ids []string) [][]string {
	if len(ids) <= 1 {
		return [][]string{slices.Clone(ids)}
	}
	var all [][]string
	for i, id := range ids {
		rest := slices.Concat(ids[:i:i], ids[i+1:])
		for _, tail := range s.permutationsOf(rest) {
			all = append(all, append([]string{id}, tail...))
		}
	}
	return all
}

func (s *FlowOrderTestSuite) TestFlowDocumentParts() {
	doc := s.parseOne(`resource_type: flow
id: f
flowType: DEVICE_GRANT
nodes:
- id: start
  type: START
- id: first
  type: CALL
  flow:
    ref: x
- id: second
  type: CALL
  flow:
    ref: y
- id: again
  type: CALL
  flow:
    ref: x
- id: no-target
  type: CALL
- id: not-a-call
  type: TASK_EXECUTION
  flow:
    ref: z
`)
	s.Equal(flowHead{ID: "f", FlowType: "DEVICE_GRANT"}, headOf(doc))
	s.Equal([]string{"x", "y"}, callsOf(doc))

	var empty yaml.Node
	s.Equal(flowHead{}, headOf(parsedDocument{Node: &empty}))
	s.Empty(callsOf(parsedDocument{Node: &empty}))
	s.Equal(flowHead{}, headOf(parsedDocument{}))
	s.Empty(callsOf(parsedDocument{}))
}

// flowDocumentText is a flow document with one CALL node per target, as an import request carries it.
func flowDocumentText(id, flowType string, calls ...string) string {
	text := fmt.Sprintf("resource_type: flow\nid: %s\nhandle: %s\nname: %s\nflowType: %s\nouId: ou-1\nnodes:\n",
		id, id, id, flowType)
	for i, target := range calls {
		text += fmt.Sprintf("- id: call_%d\n  type: CALL\n  flow:\n    ref: %s\n  onSuccess: end\n", i, target)
	}
	return text
}

// flowServer returns a flow service mock that already holds the given flows. Like the real service, it refuses to
// create a flow of a checked type whose CALL target is not stored. The handles it creates are recorded in order.
func (s *FlowOrderTestSuite) flowServer(stored ...string) (*flowAdapterMock, *[]string) {
	held := map[string]bool{}
	for _, id := range stored {
		held[id] = true
	}
	created := []string{}

	flows := newFlowAdapterMock(s.T())
	flows.EXPECT().ResolveFlowOU(mock.Anything, mock.Anything).Return(nil)
	flows.EXPECT().GetFlow(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, flowID string) (*providers.CompleteFlowDefinition, *tidcommon.ServiceError) {
			if !held[flowID] {
				return nil, &flowmgt.ErrorFlowNotFound
			}
			return &providers.CompleteFlowDefinition{ID: flowID}, nil
		})
	flows.EXPECT().GetFlowByHandle(mock.Anything, mock.Anything, mock.Anything).Return(nil, &flowmgt.ErrorFlowNotFound)
	flows.EXPECT().CreateFlow(mock.Anything, mock.Anything).RunAndReturn(
		func(_ context.Context, flowDef *flowmgt.FlowDefinition) (
			*providers.CompleteFlowDefinition, *tidcommon.ServiceError,
		) {
			if checkedAgainstCalls(string(flowDef.FlowType)) {
				for _, node := range flowDef.Nodes {
					if node.Type == string(common.NodeTypeCall) && node.Flow != nil && !held[node.Flow.Ref] {
						return nil, &flowmgt.ErrorCallTargetFlowNotFound
					}
				}
			}
			held[flowDef.ID] = true
			created = append(created, flowDef.Handle)
			return &providers.CompleteFlowDefinition{ID: flowDef.ID, Name: flowDef.Name}, nil
		})
	return flows, &created
}

func (s *FlowOrderTestSuite) importFlows(flows flowAdapter, documents ...string) *ImportResponse {
	svc := newTestImportService(nil)
	svc.(*importService).flowService = flows

	resp, err := svc.ImportResources(context.Background(), &ImportRequest{
		Content: strings.Join(documents, "---\n"),
		Options: &ImportOptions{Upsert: boolPtr(true), ContinueOnError: boolPtr(true), Target: importTargetRuntime},
	})
	s.Require().Nil(err)
	s.Require().NotNil(resp)
	return resp
}

func (s *FlowOrderTestSuite) TestImportResourcesCreatesADeviceGrantFlowAfterTheFlowsItCalls() {
	flows, created := s.flowServer("stored-login")

	resp := s.importFlows(flows,
		flowDocumentText("device", checkedType, "login", "stored-login"),
		flowDocumentText("login", loginType, "registration"),
		flowDocumentText("registration", "REGISTRATION", "login"),
		flowDocumentText("signout", "SIGNOUT"),
	)

	s.Equal(4, resp.Summary.Imported)
	s.Equal(0, resp.Summary.Failed)
	s.Equal([]string{"login", "device", "registration", "signout"}, *created)
}

func (s *FlowOrderTestSuite) TestImportResourcesRefusesADeviceGrantFlowThatCallsAFlowThatIsNowhere() {
	flows, created := s.flowServer()

	resp := s.importFlows(flows,
		flowDocumentText("device", checkedType, "nowhere"),
		flowDocumentText("login", loginType),
		flowDocumentText("signout", "SIGNOUT"),
	)

	s.Equal(2, resp.Summary.Imported)
	s.Equal(1, resp.Summary.Failed)
	var refused []ImportItemOutcome
	for _, outcome := range resp.Results {
		if outcome.Status != statusSuccess {
			refused = append(refused, outcome)
		}
	}
	s.Require().Len(refused, 1)
	s.Equal(flowmgt.ErrorCallTargetFlowNotFound.Code, refused[0].Code)
	s.Equal([]string{"login", "signout"}, *created)
}

func (s *FlowOrderTestSuite) TestImportResourcesWithoutDeviceGrantFlowsKeepsTheFlowOrder() {
	flows, created := s.flowServer()

	resp := s.importFlows(flows,
		flowDocumentText("login", loginType, "registration"),
		flowDocumentText("registration", "REGISTRATION", "login"),
		flowDocumentText("signout", "SIGNOUT"),
	)

	s.Equal(3, resp.Summary.Imported)
	s.Equal([]string{"login", "registration", "signout"}, *created)
}
