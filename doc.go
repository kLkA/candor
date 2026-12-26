// Package candor is a base for clients and command line tools that talk to a remote service on
// behalf of a person or an AI agent.
//
// It holds the parts that do not depend on the service: a [Refusal] with a fixed list of causes, a
// [Plan] that shows a write before it runs, [Apply] that runs a plan once and only when its target
// did not change, a [Confirmer] that says yes or no, a [Secret] that does not print itself, and a
// [Report] of what an account can do.
package candor
