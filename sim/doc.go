// Package sim is a coin-set simulator: it checks spend bundles the way a
// full node's mempool does, so drivers can be tested without a node.
//
// Sim holds the coin set and a mempool: Mint creates coins, PushTx offers
// a bundle to the mempool, and Farm makes the next block. Handler serves
// it as a full node's RPC API, for rpc.Client.
//
// Validate is the stateless part, a port of chia_rs's
// validate_clvm_and_signature: it runs each puzzle, parses and checks the
// conditions, and verifies the aggregated signature. CheckTimeLocks checks
// the time locks against coin records. Rejections are *Error values whose
// Code is the number and name the node reports.
//
// Forks.Flags gives the rules at a height, hard fork 2's included. The
// simulator checks spend bundles, as the mempool does; it does not build
// hard fork 2's serde_2026 block generators.
package sim
