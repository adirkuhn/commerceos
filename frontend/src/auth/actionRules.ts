import actions from './actionRules.json'

// The actions the admin offers a read-only user only with a rule (#222):
// for each, the rules its button checks and every write route it calls.
// The backend test TestEveryAdminActionIsCoveredByItsRules (cmd/api)
// sends each route as a read-only user holding just those rules, so an
// action never stops halfway with READ_ONLY_ROLE; the tests next to each
// action check that it calls no route missing here.
export type Action = keyof typeof actions

// The rules the button of action checks (all of them).
export function actionRules(action: Action): readonly string[] {
  return actions[action].rules
}

// The write routes ("METHOD /api/v1/path/:param") action calls.
export function actionRoutes(action: Action): readonly string[] {
  return actions[action].routes
}
