// Package sim is a coin-set simulator: it checks spend bundles the way a
// full node's mempool does, so drivers can be tested without a node.
//
// Validate is the stateless part, a port of chia_rs's
// validate_clvm_and_signature: it runs each puzzle, parses and checks the
// conditions, and verifies the aggregated signature. Rejections are *Error
// values whose Code is the number and name the node reports.
//
// The simulator follows mainnet's rules before hard fork 2. It does not
// implement the hard fork 2 cost of a bundle's bytes (InternedSpendList).
package sim
