//! Writes chia_rs's verdicts on spend bundles under hard fork 2's rules,
//! in the form of sim/testdata/validate.json.gz, which tools/gen_vectors.py
//! writes for the rules before it:
//!
//! - "mempool" and "consensus": the bundles of validate.json.gz's
//!   corpora of the same names, checked with hard fork 2's flags.
//! - "real": chia_rs's test bundles, spends seen on mainnet, checked with
//!   the mempool's hard fork 2 flags and without their signatures, as
//!   chia_rs's get_conditions_from_spendbundle does. Their
//!   puzzles repeat atoms and subtrees, which the interned cost counts once.
//!
//! The constants are chia_rs's TEST_CONSTANTS (mainnet's genesis) with
//! testnet11's fork heights, at the height of its hard fork 2.

use std::io::{Read, Write};
use std::time::Duration;

use anyhow::Context;
use chia_consensus::consensus_constants::TEST_CONSTANTS;
use chia_consensus::flags::{ConsensusFlags, MEMPOOL_MODE};
use chia_consensus::allocator::make_allocator;
use chia_consensus::owned_conditions::OwnedSpendBundleConditions;
use chia_consensus::spendbundle_conditions::run_spendbundle;
use chia_consensus::spendbundle_validation::{get_flags_for_height_and_constants, validate_clvm_and_signature};
use chia_protocol::SpendBundle;
use chia_traits::Streamable;
use serde_json::{json, Value};

const HEIGHT: u32 = 5_086_000;

fn opt<T: Into<Value>>(v: Option<T>) -> Value {
    v.map_or(Value::Null, Into::into)
}

fn verdict(raw: &[u8], flags: ConsensusFlags, max_cost: u64, c: &chia_consensus::consensus_constants::ConsensusConstants) -> anyhow::Result<Value> {
    let sb = SpendBundle::from_bytes(raw).context("spend bundle")?;
    let bundle = hex::encode(raw);
    // validate_clvm_and_signature checks the signature whatever the
    // flags; without it, run_spendbundle, as get_conditions_from_spendbundle
    let result = if flags.contains(ConsensusFlags::DONT_VALIDATE_SIGNATURE) {
        let mut a = make_allocator(ConsensusFlags::LIMIT_HEAP);
        run_spendbundle(&mut a, &sb, max_cost, flags, c, None).map(|(sbc, _)| OwnedSpendBundleConditions::from(&a, sbc))
    } else {
        validate_clvm_and_signature(&sb, max_cost, c, flags, Duration::from_secs(3600)).map(|(sbc, _)| sbc)
    };
    let sbc = match result {
        Ok(sbc) => sbc,
        Err(e) => return Ok(json!({"bundle": bundle, "error": u32::from(e.error_code())})),
    };
    let spends: Vec<Value> = sbc
        .spends
        .iter()
        .map(|s| {
            let mut cc: Vec<Value> = s
                .create_coin
                .iter()
                .map(|(ph, a, h)| json!([hex::encode(ph), a, h.as_ref().map(hex::encode)]))
                .collect();
            cc.sort_by_key(|v| v.to_string());
            json!({
                "coin_id": hex::encode(s.coin_id), "height_relative": opt(s.height_relative),
                "seconds_relative": opt(s.seconds_relative), "before_height_relative": opt(s.before_height_relative),
                "before_seconds_relative": opt(s.before_seconds_relative), "birth_height": opt(s.birth_height),
                "birth_seconds": opt(s.birth_seconds), "execution_cost": s.execution_cost,
                "condition_cost": s.condition_cost, "create_coin": cc,
            })
        })
        .collect();
    Ok(json!({"bundle": bundle, "result": {
        "cost": sbc.cost, "execution_cost": sbc.execution_cost, "condition_cost": sbc.condition_cost,
        "reserve_fee": sbc.reserve_fee, "removal_amount": sbc.removal_amount.to_string(),
        "addition_amount": sbc.addition_amount.to_string(), "height_absolute": sbc.height_absolute,
        "seconds_absolute": sbc.seconds_absolute, "before_height_absolute": opt(sbc.before_height_absolute),
        "before_seconds_absolute": opt(sbc.before_seconds_absolute), "spends": spends,
    }}))
}

fn main() -> anyhow::Result<()> {
    let bundles_dir = std::env::args().nth(1).context("usage: hf2-vectors path/to/chia_rs/test-bundles")?;
    let mut c = TEST_CONSTANTS.clone();
    c.hard_fork2_height = HEIGHT;
    c.soft_fork8_height = 3_755_000;
    c.soft_fork9_height = 3_924_000;
    let consensus = get_flags_for_height_and_constants(HEIGHT, &c);
    let mempool = consensus | MEMPOOL_MODE;

    let mut text = String::new();
    flate2::read::GzDecoder::new(std::fs::File::open("sim/testdata/validate.json.gz")?).read_to_string(&mut text)?;
    let before: Value = serde_json::from_str(&text)?;
    let max_cost = before["max_cost"].as_u64().context("max_cost")?;

    let mut corpora = Vec::new();
    for (name, flags) in [("mempool", mempool), ("consensus", consensus)] {
        let src = before["corpora"].as_array().unwrap().iter().find(|c| c["name"] == name).context(name)?;
        let mut cases = Vec::new();
        for case in src["cases"].as_array().unwrap() {
            cases.push(verdict(&hex::decode(case["bundle"].as_str().unwrap())?, flags, max_cost, &c)?);
        }
        corpora.push(json!({"name": name, "flags": flags.bits(), "cases": cases}));
    }

    let real = mempool | ConsensusFlags::DONT_VALIDATE_SIGNATURE;
    let mut paths: Vec<_> = std::fs::read_dir(&bundles_dir)?
        .map(|e| e.unwrap().path())
        .filter(|p| p.extension().is_some_and(|x| x == "bundle"))
        .collect();
    paths.sort();
    let mut cases = Vec::new();
    for p in paths {
        cases.push(verdict(&std::fs::read(&p)?, real, max_cost, &c).with_context(|| p.display().to_string())?);
    }
    corpora.push(json!({"name": "real", "flags": real.bits(), "cases": cases}));

    for cp in &corpora {
        let cases = cp["cases"].as_array().unwrap();
        let ok = cases.iter().filter(|c| c.get("error").is_none()).count();
        eprintln!("{}: {} cases, {} accepted", cp["name"], cases.len(), ok);
    }
    let out = json!({"height": HEIGHT, "max_cost": max_cost, "corpora": corpora});
    let mut gz = flate2::write::GzEncoder::new(std::fs::File::create("sim/testdata/hardfork2.json.gz")?, flate2::Compression::best());
    gz.write_all(out.to_string().as_bytes())?;
    gz.finish()?;
    Ok(())
}
