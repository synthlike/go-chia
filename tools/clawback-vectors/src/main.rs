//! Prints CHIP-0044 clawback vectors from chia-wallet-sdk's ClawbackV2 as
//! JSON: the puzzle hash, merkle root and path hashes of clawbacks, the
//! memo that describes them, and the puzzle and solution of each spend
//! path, with standard puzzles of two fixed keys as sender and receiver.

use chia_bls::SecretKey;
use chia_protocol::Bytes32;
use chia_sdk_driver::{ClawbackV2, SpendContext, StandardLayer};
use chia_sdk_types::Conditions;
use clvm_traits::clvm_list;
use clvm_utils::ToTreeHash;

fn spend_json(ctx: &mut SpendContext, s: chia_sdk_driver::Spend) -> anyhow::Result<serde_json::Value> {
    Ok(serde_json::json!({
        "puzzle": hex::encode(ctx.serialize(&s.puzzle)?),
        "solution": hex::encode(ctx.serialize(&s.solution)?),
    }))
}

fn main() -> anyhow::Result<()> {
    let sender_sk = SecretKey::from_seed(&[0x61; 32]);
    let receiver_sk = SecretKey::from_seed(&[0x62; 32]);
    // the keys are used as the standard puzzles' synthetic keys
    let sender = StandardLayer::new(sender_sk.public_key());
    let receiver = StandardLayer::new(receiver_sk.public_key());
    let sender_ph: Bytes32 = sender.tree_hash().into();
    let receiver_ph: Bytes32 = receiver.tree_hash().into();

    let mut cases = Vec::new();
    for (seconds, amount, hinted) in [(1_800_000_100u64, 1000u64, false), (1_800_000_100, 1000, true), (7, 1, false)] {
        let ctx = &mut SpendContext::new();
        let c = ClawbackV2::new(sender_ph, receiver_ph, seconds, amount, hinted);
        let ph: Bytes32 = c.tree_hash().into();
        let memo = ctx.alloc(&clvm_list!(receiver_ph, c.memo()))?;
        let memos = hex::encode(ctx.serialize(&memo)?);
        let recover = c.recover_spend(ctx, &sender, Conditions::new())?;
        let recover = spend_json(ctx, recover)?;
        let force = c.force_spend(ctx, &sender, Conditions::new())?;
        let force = spend_json(ctx, force)?;
        let finish = c.finish_spend(ctx, &receiver, Conditions::new())?;
        let finish = spend_json(ctx, finish)?;
        let push = c.push_through_spend(ctx)?;
        let push = spend_json(ctx, push)?;
        cases.push(serde_json::json!({
            "seconds": seconds, "amount": amount, "hinted": hinted,
            "puzzle_hash": hex::encode(ph),
            "merkle_root": hex::encode(c.merkle_tree().root()),
            "sender_path_hash": hex::encode(c.sender_path_hash()),
            "receiver_path_hash": hex::encode(c.receiver_path_hash()),
            "push_through_path_hash": hex::encode(c.push_through_path_hash()),
            "memos": memos,
            "recover": recover, "force": force, "finish": finish, "push_through": push,
        }));
    }
    let out = serde_json::json!({
        "sdk_commit": "4e2a6c67841c12b6fab98c0d4c4342b03ade74eb",
        "sender_sk": hex::encode(sender_sk.to_bytes()),
        "receiver_sk": hex::encode(receiver_sk.to_bytes()),
        "sender_puzzle_hash": hex::encode(sender_ph),
        "receiver_puzzle_hash": hex::encode(receiver_ph),
        "cases": cases,
    });
    println!("{}", serde_json::to_string_pretty(&out)?);
    Ok(())
}
