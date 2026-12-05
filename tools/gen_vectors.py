"""Generates go-chia's test vectors with chia-blockchain.

Usage: python gen_vectors.py CHIA_BLOCKCHAIN_CHECKOUT GO_CHIA_REPO

It needs a Python environment with chia-blockchain's dependencies
(chia_rs, clvm, ...). The vectors were generated with chia-blockchain
ee31a4c (2026-12-03) and chia_rs 0.55.
"""

import gzip
import hashlib
import json
import os
import random
import subprocess
import sys

sys.path.insert(0, sys.argv[1])
REPO = sys.argv[2]

from chia.types.blockchain_format.program import Program  # noqa: E402
from chia_rs import Coin  # noqa: E402
from chia_rs.sized_bytes import bytes32  # noqa: E402
from chia_rs.sized_ints import uint32, uint64  # noqa: E402

rng = random.Random(7)


def b32() -> bytes32:
    return bytes32(bytes(rng.getrandbits(8) for _ in range(32)))


def sp(p: Program) -> object:
    """p as the SerializedProgram coin spends hold."""
    from chia.types.blockchain_format.serialized_program import SerializedProgram

    return SerializedProgram.from_bytes(bytes(p))


def write(rel: str, data: object) -> None:
    path = os.path.join(REPO, rel)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        json.dump(data, f, indent=1)
        f.write("\n")


def write_gz(rel: str, data: object) -> None:
    """write, compressed, without a timestamp so the file is reproducible."""
    path = os.path.join(REPO, rel)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "wb") as raw, gzip.GzipFile(fileobj=raw, mode="wb", mtime=0) as fh:
        fh.write(json.dumps(data).encode())


def chia_vectors() -> None:
    from chia.wallet.cat_wallet.cat_utils import CAT_MOD

    coins = []
    for amount in [0, 1, 127, 128, 255, 256, 1000, 2**31, 2**63, 2**64 - 1]:
        c = Coin(b32(), b32(), uint64(amount))
        coins.append({"parent": c.parent_coin_info.hex(), "puzzle_hash": c.puzzle_hash.hex(),
                      "amount": amount, "id": c.name().hex()})
    values = [0, 1, -1, 127, 128, -128, 255, 2**64, b"", b"\x00", b"hello", bytes(63), bytes(64),
              bytes(8191), bytes(8192), [1, 2, 3], [b"a", [b"b", []], (1, 2)], (b"x", b"y")]
    programs = []
    for v in values:
        p = Program.to(v)
        programs.append({"hex": bytes(p).hex(), "tree_hash": p.get_tree_hash().hex()})
    args = [Program.to(b32()), Program.to(42), Program.to([1, (2, 3)])]
    curried = CAT_MOD.curry(*args)
    curry = {"mod": bytes(CAT_MOD).hex(), "args": [bytes(a).hex() for a in args],
             "curried": bytes(curried).hex(), "tree_hash": curried.get_tree_hash().hex()}
    write("chia/testdata/vectors.json", {"coins": coins, "programs": programs, "curry": curry})


def bls_vectors() -> None:
    from chia_rs import AugSchemeMPL, G2Element

    keys = []
    sigs = []
    for i in range(4):
        sk = AugSchemeMPL.key_gen(bytes([i]) * 32)
        msg = bytes(rng.getrandbits(8) for _ in range(i * 20))
        sig = AugSchemeMPL.sign(sk, msg)
        keys.append({"sk": bytes(sk).hex(), "pk": bytes(sk.get_g1()).hex(), "msg": msg.hex(), "sig": bytes(sig).hex()})
        sigs.append(sig)
    pk_sum = keys and bytes(AugSchemeMPL.key_gen(bytes([0]) * 32).get_g1() + AugSchemeMPL.key_gen(bytes([1]) * 32).get_g1()).hex()
    write("bls/testdata/vectors.json", {
        "keys": keys,
        "aggregate": bytes(AugSchemeMPL.aggregate(sigs)).hex(),
        "pk_sum_0_1": pk_sum,
        "infinity_sig": bytes(G2Element()).hex(),
    })


def spend_bundle_vectors() -> None:
    from chia_rs import AugSchemeMPL, CoinSpend, SpendBundle

    from chia.types.blockchain_format.serialized_program import SerializedProgram

    spends = []
    for amount in [1, 1_000_000_000_000]:
        puzzle = Program.to((1, [[51, b32(), amount], [51, b32(), 0]]))
        coin = Coin(b32(), puzzle.get_tree_hash(), uint64(amount))
        spends.append(CoinSpend(coin, SerializedProgram.from_bytes(bytes(puzzle)), SerializedProgram.from_bytes(bytes(Program.to([])))))
    sig = AugSchemeMPL.sign(AugSchemeMPL.key_gen(bytes(32)), b"msg")
    sb = SpendBundle(spends, sig)
    write("chia/testdata/spend_bundle.json", {
        "bytes": bytes(sb).hex(),
        "id": sb.name().hex(),
        "json": sb.to_json_dict(),
        "additions": [{"parent": c.parent_coin_info.hex(), "puzzle_hash": c.puzzle_hash.hex(), "amount": c.amount}
                      for c in sb.additions()],
    })


def conditions_vectors() -> None:
    from chia.types.condition_opcodes import ConditionOpcode
    from chia.util.hash import std_hash

    opcodes = {op.name: op.value[0] for op in ConditionOpcode}
    ph, coin_id = b32(), b32()
    write("conditions/testdata/vectors.json", {
        "opcodes": opcodes,
        "puzzle_hash": ph.hex(),
        "coin_id": coin_id.hex(),
        "create_coin": bytes(Program.to([51, ph, 1000])).hex(),
        "create_coin_memo": bytes(Program.to([51, ph, 2**64 - 1, [ph, b"note"]])).hex(),
        "reserve_fee": bytes(Program.to([52, 0])).hex(),
        "coin_announcement_id": std_hash(coin_id + b"hello").hex(),
        "puzzle_announcement_id": std_hash(ph + b"hello").hex(),
    })


def address_vectors() -> None:
    from chia.util.bech32m import encode_puzzle_hash

    out = []
    for prefix in ["xch", "txch"]:
        for _ in range(3):
            ph = b32()
            out.append({"puzzle_hash": ph.hex(), "prefix": prefix, "address": encode_puzzle_hash(ph, prefix)})
    write("address/testdata/vectors.json", out)

    # bech32m of arbitrary length, as offers use it: the payloads come from
    # sha256 so that the random vectors elsewhere stay as they are
    from chia.util.bech32m import bech32_encode, convertbits

    out = []
    for n in [0, 1, 20, 33, 200, 2000]:
        data = b"".join(hashlib.sha256(n.to_bytes(2, "big") + i.to_bytes(2, "big")).digest() for i in range(n // 32 + 1))[:n]
        out.append({"prefix": "offer", "data": data.hex(), "encoded": bech32_encode("offer", convertbits(list(data), 8, 5))})
    write("address/testdata/bytes.json", out)


def network_vectors() -> None:
    from chia.consensus.default_constants import DEFAULT_CONSTANTS as C

    names = ["ME", "PARENT", "PUZZLE", "AMOUNT", "PUZZLE_AMOUNT", "PARENT_AMOUNT", "PARENT_PUZZLE"]
    write("network/testdata/mainnet.json",
          {n: getattr(C, f"AGG_SIG_{n}_ADDITIONAL_DATA").hex() for n in names})


def puzzle_vectors() -> None:
    import chia_puzzles_py.programs as p

    names = ["P2_DELEGATED_PUZZLE_OR_HIDDEN_PUZZLE", "CAT_PUZZLE", "EVERYTHING_WITH_SIGNATURE", "GENESIS_BY_COIN_ID",
             "DELEGATED_TAIL", "SINGLETON_TOP_LAYER_V1_1", "SINGLETON_LAUNCHER", "P2_SINGLETON", "SETTLEMENT_PAYMENT",
             "NFT_STATE_LAYER", "NFT_OWNERSHIP_LAYER", "NFT_OWNERSHIP_TRANSFER_PROGRAM_ONE_WAY_CLAIM_WITH_ROYALTIES",
             "NFT_METADATA_UPDATER_DEFAULT", "DID_INNERPUZ",
             "P2_1_OF_N", "AUGMENTED_CONDITION", "EVERYTHING_WITH_SINGLETON"]
    write("puzzles/testdata/hashes.json", {n: getattr(p, n + "_HASH").hex() for n in names})


def sign_bundle(spends, sks, validate=True) -> object:
    """Signs coin spends with chia's condition tools and validates the
    bundle with chia_rs's mempool validation, unless validate is false (for
    half a trade, which is not valid alone)."""
    from chia_rs import AugSchemeMPL, SpendBundle, validate_clvm_and_signature

    from chia.consensus.condition_tools import conditions_dict_for_solution, pkm_pairs_for_conditions_dict
    from chia.consensus.default_constants import DEFAULT_CONSTANTS as C

    keys = {bytes(sk.get_g1()): sk for sk in sks}
    sigs = []
    for cs in spends:
        conds = conditions_dict_for_solution(cs.puzzle_reveal, cs.solution, C.MAX_BLOCK_COST_CLVM)
        for pk, msg in pkm_pairs_for_conditions_dict(conds, cs.coin, C.AGG_SIG_ME_ADDITIONAL_DATA):
            sigs.append(AugSchemeMPL.sign(keys[bytes(pk)], msg))
    sb = SpendBundle(spends, AugSchemeMPL.aggregate(sigs))
    if validate:
        validate_clvm_and_signature(sb, C.MAX_BLOCK_COST_CLVM, C, 0)
    return sb


def standard_vectors() -> None:
    from chia_rs import AugSchemeMPL, CoinSpend

    from chia.types.condition_opcodes import ConditionOpcode as Op
    from chia.util.bech32m import encode_puzzle_hash
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import (
        DEFAULT_HIDDEN_PUZZLE_HASH,
        calculate_synthetic_public_key,
        calculate_synthetic_secret_key,
        puzzle_for_pk,
        solution_for_conditions,
    )

    keys = []
    sks = []
    for seed in [b"\x11", b"\x22"]:
        sk = AugSchemeMPL.key_gen(seed * 32)
        pk = sk.get_g1()
        ph = puzzle_for_pk(pk).get_tree_hash()
        synth_sk = calculate_synthetic_secret_key(sk, DEFAULT_HIDDEN_PUZZLE_HASH)
        sks.append(synth_sk)
        keys.append({
            "sk": bytes(sk).hex(), "pk": bytes(pk).hex(),
            "synthetic_pk": bytes(calculate_synthetic_public_key(pk, DEFAULT_HIDDEN_PUZZLE_HASH)).hex(),
            "synthetic_sk": bytes(synth_sk).hex(),
            "puzzle": bytes(puzzle_for_pk(pk)).hex(), "puzzle_hash": ph.hex(),
            "address": encode_puzzle_hash(ph, "xch"), "testnet_address": encode_puzzle_hash(ph, "txch"),
        })
    ph0 = bytes32.fromhex(keys[0]["puzzle_hash"])
    ph1 = bytes32.fromhex(keys[1]["puzzle_hash"])
    puzzle = puzzle_for_pk(AugSchemeMPL.key_gen(b"\x11" * 32).get_g1())
    coins = [Coin(b32(), ph0, uint64(1000)), Coin(b32(), ph0, uint64(500))]
    # the spends standard.Layer.Send makes for: pay 1200 to ph1 (hinted), fee 100, change to ph0
    primary = [[Op.CREATE_COIN, ph1, 1200, [ph1]], [Op.CREATE_COIN, ph0, 200], [Op.RESERVE_FEE, 100]]
    other = [[Op.ASSERT_CONCURRENT_SPEND, coins[0].name()]]
    spends = [CoinSpend(coins[0], sp(puzzle), sp(solution_for_conditions(primary))),
              CoinSpend(coins[1], sp(puzzle), sp(solution_for_conditions(other)))]
    sb = sign_bundle(spends, sks[:1])
    write("puzzles/standard/testdata/vectors.json", {
        "keys": keys,
        "coins": [{"parent_coin_info": "0x" + c.parent_coin_info.hex(), "puzzle_hash": "0x" + c.puzzle_hash.hex(),
                   "amount": c.amount} for c in coins],
        "bundle": bytes(sb).hex(),
    })


def sign_vectors() -> None:
    from chia.consensus.condition_tools import agg_sig_additional_data, make_aggsig_final_message
    from chia.consensus.default_constants import DEFAULT_CONSTANTS as C
    from chia.types.condition_opcodes import ConditionOpcode as Op

    coin = Coin(b32(), b32(), uint64(123456))
    data = agg_sig_additional_data(C.AGG_SIG_ME_ADDITIONAL_DATA)
    msg = b"message"
    ops = [Op.AGG_SIG_PARENT, Op.AGG_SIG_PUZZLE, Op.AGG_SIG_AMOUNT, Op.AGG_SIG_PUZZLE_AMOUNT,
           Op.AGG_SIG_PARENT_AMOUNT, Op.AGG_SIG_PARENT_PUZZLE, Op.AGG_SIG_ME]
    write("sign/testdata/messages.json", {
        "coin": {"parent_coin_info": "0x" + coin.parent_coin_info.hex(), "puzzle_hash": "0x" + coin.puzzle_hash.hex(),
                 "amount": coin.amount},
        "message": msg.hex(),
        "final": {str(op.value[0]): make_aggsig_final_message(op, msg, coin, data).hex() for op in ops},
    })


def spend_json(cs) -> dict:
    return {"coin": coin_json(cs.coin), "puzzle_reveal": "0x" + bytes(cs.puzzle_reveal).hex(),
            "solution": "0x" + bytes(cs.solution).hex()}


def coin_json(c) -> dict:
    return {"parent_coin_info": "0x" + c.parent_coin_info.hex(), "puzzle_hash": "0x" + c.puzzle_hash.hex(),
            "amount": c.amount}


def cat_vectors() -> None:
    from chia_rs import AugSchemeMPL, CoinSpend

    from chia.types.condition_opcodes import ConditionOpcode as Op
    from chia.wallet.cat_wallet.cat_utils import CAT_MOD, SpendableCAT, construct_cat_puzzle, \
        unsigned_spend_bundle_for_spendable_cats
    from chia.wallet.lineage_proof import LineageProof
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import (
        DEFAULT_HIDDEN_PUZZLE_HASH, calculate_synthetic_secret_key, puzzle_for_pk, solution_for_conditions)
    from chia_puzzles_py.programs import EVERYTHING_WITH_SIGNATURE, GENESIS_BY_COIN_ID

    sk0 = AugSchemeMPL.key_gen(b"\x11" * 32)
    sk1 = AugSchemeMPL.key_gen(b"\x22" * 32)
    synth0 = calculate_synthetic_secret_key(sk0, DEFAULT_HIDDEN_PUZZLE_HASH)
    inner0 = puzzle_for_pk(sk0.get_g1())
    ph0 = inner0.get_tree_hash()
    ph1 = puzzle_for_pk(sk1.get_g1()).get_tree_hash()

    def issuance(make_tail, keys):
        # what cat.issue builds: the XCH coin pays the eve coin, fee and change
        xch = Coin(b32(), ph0, uint64(10000))
        tail = make_tail(xch)
        asset = tail.get_tree_hash()
        eve_ph = construct_cat_puzzle(CAT_MOD, asset, inner0).get_tree_hash()
        xch_conds = [[Op.CREATE_COIN, eve_ph, 1000], [Op.CREATE_COIN, ph0, 8990], [Op.RESERVE_FEE, 10]]
        eve = Coin(xch.name(), eve_ph, uint64(1000))
        inner_sol = solution_for_conditions([[Op.CREATE_COIN, ph0, 1000, [ph0]], [Op.CREATE_COIN, None, -113, tail, []]])
        cat_spends = unsigned_spend_bundle_for_spendable_cats(
            CAT_MOD, [SpendableCAT(eve, asset, inner0, inner_sol, lineage_proof=LineageProof())]).coin_spends
        spends = [CoinSpend(xch, sp(inner0), sp(solution_for_conditions(xch_conds)))] + list(cat_spends)
        sb = sign_bundle(spends, keys)
        return {"xch_coin": coin_json(xch), "asset_id": asset.hex(), "bundle": bytes(sb).hex()}

    by_coin = issuance(lambda xch: Program.from_bytes(GENESIS_BY_COIN_ID).curry(xch.name()), [synth0])
    sig_tail = Program.from_bytes(EVERYTHING_WITH_SIGNATURE).curry(sk1.get_g1())
    with_sig = issuance(lambda xch: sig_tail, [synth0, sk1])
    with_sig["tail_pk"] = bytes(sk1.get_g1()).hex()

    # a transfer of two CAT coins whose parents were CATs
    asset = sig_tail.get_tree_hash()
    cat_ph0 = construct_cat_puzzle(CAT_MOD, asset, inner0).get_tree_hash()
    parents = [Coin(b32(), cat_ph0, uint64(600)), Coin(b32(), cat_ph0, uint64(400))]
    coins = [Coin(p.name(), cat_ph0, p.amount) for p in parents]
    primary = solution_for_conditions([[Op.CREATE_COIN, ph1, 700, [ph1]], [Op.CREATE_COIN, ph0, 300, [ph0]]])
    cats = [SpendableCAT(c, asset, inner0, primary if i == 0 else solution_for_conditions([]),
                         lineage_proof=LineageProof(p.parent_coin_info, ph0, uint64(p.amount)))
            for i, (c, p) in enumerate(zip(coins, parents))]
    transfer = sign_bundle(list(unsigned_spend_bundle_for_spendable_cats(CAT_MOD, cats).coin_spends), [synth0])
    write("puzzles/cat/testdata/vectors.json", {
        "genesis_by_coin_id": by_coin,
        "everything_with_signature": with_sig,
        "transfer": {"asset_id": asset.hex(), "parents": [coin_json(p) for p in parents],
                     "coins": [coin_json(c) for c in coins], "bundle": bytes(transfer).hex()},
    })


def singleton_vectors() -> None:
    from chia_rs import AugSchemeMPL, CoinSpend

    from chia.types.condition_opcodes import ConditionOpcode as Op
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import (
        DEFAULT_HIDDEN_PUZZLE_HASH, calculate_synthetic_secret_key, puzzle_for_pk, solution_for_conditions)
    from chia.wallet.puzzles import singleton_top_layer_v1_1 as st

    sk0 = AugSchemeMPL.key_gen(b"\x11" * 32)
    sk1 = AugSchemeMPL.key_gen(b"\x22" * 32)
    synth0 = calculate_synthetic_secret_key(sk0, DEFAULT_HIDDEN_PUZZLE_HASH)
    synth1 = calculate_synthetic_secret_key(sk1, DEFAULT_HIDDEN_PUZZLE_HASH)
    inner0, inner1 = puzzle_for_pk(sk0.get_g1()), puzzle_for_pk(sk1.get_g1())
    ph0, ph1 = inner0.get_tree_hash(), inner1.get_tree_hash()

    # launch: the XCH coin creates the launcher, change and fee, in the
    # order standard.Layer.Send writes them, then asserts the announcement
    xch = Coin(b32(), ph0, uint64(10000))
    (create_launcher, assert_ann), launcher_spend = st.launch_conditions_and_coinsol(xch, inner0, [], uint64(1))
    xch_conds = [create_launcher, [Op.CREATE_COIN, ph0, 9989], [Op.RESERVE_FEE, 10], assert_ann]
    launch = sign_bundle([CoinSpend(xch, sp(inner0), sp(solution_for_conditions(xch_conds))), launcher_spend], [synth0])
    launcher_id = launcher_spend.coin.name()

    # the eve coin goes to key 1
    eve = Coin(launcher_id, st.puzzle_hash_for_singleton(launcher_id, ph0), uint64(1))
    eve_sol = st.solution_for_singleton(st.lineage_proof_for_coinsol(launcher_spend), uint64(1),
                                        solution_for_conditions([[Op.CREATE_COIN, ph1, 1, [ph1]]]))
    eve_spend = CoinSpend(eve, sp(st.puzzle_for_singleton(launcher_id, inner0)), sp(eve_sol))
    transfer = sign_bundle([eve_spend], [synth0])

    # key 1 claims a p2_singleton coin and sends it to key 0
    child = Coin(eve.name(), st.puzzle_hash_for_singleton(launcher_id, ph1), uint64(1))
    p2 = Coin(b32(), st.pay_to_singleton_puzzle(launcher_id).get_tree_hash(), uint64(5000))
    assertion, announcement, claim_spend = st.claim_p2_singleton(p2, ph1, launcher_id)
    child_conds = [[Op.CREATE_COIN, ph1, 1, [ph1]], [Op.CREATE_COIN, ph0, 5000], announcement, assertion]
    child_sol = st.solution_for_singleton(st.lineage_proof_for_coinsol(eve_spend), uint64(1),
                                          solution_for_conditions(child_conds))
    child_spend = CoinSpend(child, sp(st.puzzle_for_singleton(launcher_id, inner1)), sp(child_sol))
    claim = sign_bundle([child_spend, claim_spend], [synth1])
    write("puzzles/singleton/testdata/vectors.json", {
        "xch_coin": coin_json(xch), "launcher_id": launcher_id.hex(), "launch": bytes(launch).hex(),
        "transfer": bytes(transfer).hex(), "p2_coin": coin_json(p2), "claim": bytes(claim).hex(),
        "p2_puzzle_hash": p2.puzzle_hash.hex(),
    })


def nft_state(launcher_id, meta, p2, royalty_ph, royalty) -> Program:
    """An NFT's state layer around p2, with the ownership layer and royalty
    transfer program (no DID owner) if royalty, in basis points, is set."""
    from chia.wallet.nft_wallet.nft_puzzle_utils import (
        DefaultMetadataUpdater, DefaultTransferProgram, MetadataLayer, OwnershipLayer)
    from chia.wallet.puzzles.puzzle_drivers import UnknownPuzzle

    inner = UnknownPuzzle(known_program=p2)
    if royalty:
        inner = OwnershipLayer(current_owner=None, inner_puzzle=inner, transfer_program=DefaultTransferProgram(
            self_launcher_id=launcher_id, royalty_address=royalty_ph, royalty_basis_points=royalty))
    return MetadataLayer(inner_puzzle=inner, metadata=meta, metadata_updater=DefaultMetadataUpdater()).program


def nft_coin_spend(coin, lineage, launcher_id, meta, p2, royalty_ph, royalty, conds, p2_solution=None):
    """The spend of an NFT coin whose standard p2 puzzle outputs conds (or
    takes p2_solution)."""
    from chia_rs import CoinSpend

    from chia.wallet.puzzles import singleton_top_layer_v1_1 as st
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import solution_for_conditions

    if p2_solution is None:
        p2_solution = solution_for_conditions(conds)
    layer_sol = Program.to([[p2_solution]]) if royalty else Program.to([p2_solution])
    sol = st.solution_for_singleton(lineage, uint64(coin.amount), layer_sol)
    puzzle = st.puzzle_for_singleton(launcher_id, nft_state(launcher_id, meta, p2, royalty_ph, royalty))
    return CoinSpend(coin, sp(puzzle), sp(sol))


def nft_child(spend) -> Coin:
    """The NFT coin a spend creates, from its odd CREATE_COIN."""
    conds = Program.from_serialized(spend.puzzle_reveal).run(Program.from_serialized(spend.solution))
    out = [Coin(spend.coin.name(), bytes32(c.at("rf").as_atom()), uint64(c.at("rrf").as_int()))
           for c in conds.as_iter() if c.first().as_int() == 51 and c.at("rrf").as_int() % 2]
    assert len(out) == 1
    return out[0]


def nft_vectors() -> None:
    """Mint, transfer and metadata update bundles for an NFT with royalties
    and one without the ownership layer, built with chia's NFT layer
    classes in the order go-chia's nft package writes conditions."""
    from chia_rs import AugSchemeMPL, CoinSpend

    from chia.types.condition_opcodes import ConditionOpcode as Op
    from chia.wallet.nft_wallet.nft_puzzle_utils import (
        DefaultMetadataUpdater, DefaultTransferProgram, MetadataLayer, OwnershipLayer, NFT_METADATA_UPDATER)
    from chia.wallet.puzzles import singleton_top_layer_v1_1 as st
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import (
        DEFAULT_HIDDEN_PUZZLE_HASH, calculate_synthetic_secret_key, puzzle_for_pk, solution_for_conditions)
    from chia.wallet.puzzles.puzzle_drivers import UnknownPuzzle

    sk0 = AugSchemeMPL.key_gen(b"\x31" * 32)
    sk1 = AugSchemeMPL.key_gen(b"\x32" * 32)
    synth0 = calculate_synthetic_secret_key(sk0, DEFAULT_HIDDEN_PUZZLE_HASH)
    synth1 = calculate_synthetic_secret_key(sk1, DEFAULT_HIDDEN_PUZZLE_HASH)
    inner0, inner1 = puzzle_for_pk(sk0.get_g1()), puzzle_for_pk(sk1.get_g1())
    ph0, ph1 = inner0.get_tree_hash(), inner1.get_tree_hash()
    royalty_ph = b32()
    metadata = Program.to([("u", ["https://example.com/1.png"]), ("h", b"\x07" * 32), ("mu", []), ("lu", []),
                           ("sn", 1), ("st", 1)])
    TRANSFER = [-10, None, [], None]

    def state(launcher_id, meta, p2, royalty):
        return nft_state(launcher_id, meta, p2, royalty_ph, royalty)

    def nft_spend(coin, lineage, launcher_id, meta, p2, royalty, conds):
        return nft_coin_spend(coin, lineage, launcher_id, meta, p2, royalty_ph, royalty, conds)

    child = nft_child

    out = {}
    for name, royalty in [("royalty", 300), ("plain", 0)]:
        xch = Coin(b32(), ph0, uint64(10000))
        launcher = Coin(xch.name(), st.SINGLETON_LAUNCHER_HASH, uint64(1))
        launcher_id = launcher.name()
        (create_launcher, assert_ann), launcher_spend = st.launch_conditions_and_coinsol(
            xch, state(launcher_id, metadata, inner0, royalty), [], uint64(1))
        # mint: the XCH coin as standard.Layer.Send writes it, then the
        # launcher and the eve spend, which sends the NFT to key 1
        xch_conds = [[Op.CREATE_COIN, ph0, 10000 - 1 - 10], [Op.RESERVE_FEE, 10], create_launcher, assert_ann]
        eve = Coin(launcher_id, st.puzzle_hash_for_singleton(launcher_id, state(launcher_id, metadata, inner0, royalty).get_tree_hash()), uint64(1))
        eve_conds = [[Op.CREATE_COIN, ph1, 1, [ph1]]] + ([TRANSFER] if royalty else [])
        eve_spend = nft_spend(eve, st.lineage_proof_for_coinsol(launcher_spend), launcher_id, metadata, inner0, royalty, eve_conds)
        mint = sign_bundle([CoinSpend(xch, sp(inner0), sp(solution_for_conditions(xch_conds))), launcher_spend, eve_spend],
                           [synth0])
        # key 1 sends it back to key 0
        c1 = child(eve_spend)
        conds = [[Op.CREATE_COIN, ph0, 1, [ph0]]] + ([TRANSFER] if royalty else [])
        t_spend = nft_spend(c1, st.lineage_proof_for_coinsol(eve_spend), launcher_id, metadata, inner1, royalty, conds)
        transfer = sign_bundle([t_spend], [synth1])
        # key 0 adds a metadata URI
        c2 = child(t_spend)
        conds = [[Op.CREATE_COIN, ph0, 1, [ph0]], [-24, NFT_METADATA_UPDATER, ("mu", "https://example.com/1.json")]]
        u_spend = nft_spend(c2, st.lineage_proof_for_coinsol(t_spend), launcher_id, metadata, inner0, royalty, conds)
        update = sign_bundle([u_spend], [synth0])
        c3 = child(u_spend)
        out[name] = {
            "xch_coin": coin_json(xch), "launcher_id": launcher_id.hex(), "metadata": bytes(metadata).hex(),
            "royalty_basis_points": royalty, "mint": bytes(mint).hex(), "transfer": bytes(transfer).hex(),
            "update": bytes(update).hex(), "minted": coin_json(c1), "transferred": coin_json(c2),
            "updated": coin_json(c3),
        }
    out["royalty_puzzle_hash"] = royalty_ph.hex()
    out["keys"] = [bytes(sk0).hex(), bytes(sk1).hex()]
    write("puzzles/nft/testdata/vectors.json", out)


def offer_vectors() -> None:
    """Trades between two keys, alice the maker and bob the taker: a CAT for
    XCH, an NFT with royalties for XCH and for a CAT, and XCH for an NFT.
    The maker's and taker's spends are built from chia's primitives in the
    order go-chia's offer package writes them; the nonces, announcements,
    serialized offers, bech32 text, offered coins and completion are
    chia's Offer class, and chia_rs validates each completed trade."""
    from chia_rs import AugSchemeMPL, CoinSpend, SpendBundle

    from chia.types.condition_opcodes import ConditionOpcode as Op
    from chia.wallet.cat_wallet.cat_utils import CAT_MOD, SpendableCAT, construct_cat_puzzle, \
        unsigned_spend_bundle_for_spendable_cats
    from chia.wallet.lineage_proof import LineageProof
    from chia.wallet.puzzles import singleton_top_layer_v1_1 as st
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import (
        DEFAULT_HIDDEN_PUZZLE_HASH, calculate_synthetic_secret_key, puzzle_for_pk, solution_for_conditions)
    from chia.util.hash import std_hash
    from chia.wallet.trading.offer import OFFER_MOD, OFFER_MOD_HASH, Offer
    from chia.wallet.conditions import CreateCoin
    from chia.wallet.util.puzzle_compression import zdict_for_version
    from chia.wallet.outer_puzzles import construct_puzzle, match_puzzle
    from chia.wallet.puzzles.puzzle_drivers import UnknownPuzzle

    keys = [AugSchemeMPL.key_gen(bytes([0x41 + i]) * 32) for i in range(2)]
    royalty_ph = b32()
    metadata = Program.to([("u", ["https://example.com/2.png"]), ("h", b"\x09" * 32), ("mu", []), ("lu", []),
                           ("sn", 1), ("st", 1)])

    def party(sk):
        inner = puzzle_for_pk(sk.get_g1())
        return {"inner": inner, "ph": inner.get_tree_hash(),
                "synth": calculate_synthetic_secret_key(sk, DEFAULT_HIDDEN_PUZZLE_HASH),
                "xch": [], "cats": [], "nfts": []}

    alice, bob = party(keys[0]), party(keys[1])
    alice["xch"] = [Coin(b32(), alice["ph"], uint64(10_000_000))]
    bob["xch"] = [Coin(b32(), bob["ph"], uint64(10_000_000))]

    def give_cat(p, asset, amount):
        parent = Coin(b32(), construct_cat_puzzle(CAT_MOD, asset, p["inner"]).get_tree_hash(), uint64(amount))
        coin = Coin(parent.name(), parent.puzzle_hash, uint64(amount))
        p["cats"].append({"coin": coin, "asset": asset, "lineage": LineageProof(parent.parent_coin_info, p["ph"],
                                                                                   uint64(amount))})

    cat_a, cat_b = b32(), b32()
    give_cat(alice, cat_a, 600)
    give_cat(alice, cat_a, 400)
    give_cat(bob, cat_b, 300)

    def mint(p, bps):
        """An NFT minted to p, with its eve spend."""
        origin = Coin(b32(), b32(), uint64(1))
        launcher_id = Coin(origin.name(), st.SINGLETON_LAUNCHER_HASH, uint64(1)).name()
        state = nft_state(launcher_id, metadata, p["inner"], royalty_ph, bps)
        _, launcher_spend = st.launch_conditions_and_coinsol(origin, state, [], uint64(1))
        eve = Coin(launcher_id, st.puzzle_hash_for_singleton(launcher_id, state.get_tree_hash()), uint64(1))
        eve_spend = nft_coin_spend(eve, st.lineage_proof_for_coinsol(launcher_spend), launcher_id, metadata,
                                   p["inner"], royalty_ph, bps, [[Op.CREATE_COIN, p["ph"], 1, [p["ph"]]],
                                                                  [-10, None, [], None]])
        p["nfts"].append({"launcher_id": launcher_id, "bps": bps, "parent": eve_spend, "coin": nft_child(eve_spend)})

    mint(alice, 500)
    mint(bob, 300)
    nft1, nft2 = alice["nfts"][0], bob["nfts"][0]

    # assets: (kind, id, bps) with the settlement puzzle and chia's driver
    def settlement(asset):
        kind, aid, bps = asset
        if kind == "xch":
            return OFFER_MOD
        if kind == "cat":
            return construct_cat_puzzle(CAT_MOD, aid, OFFER_MOD)
        return st.puzzle_for_singleton(aid, nft_state(aid, metadata, OFFER_MOD, royalty_ph, bps))

    def driver(asset):
        d = match_puzzle(UnknownPuzzle(known_program=settlement(asset)))
        assert d is not None and construct_puzzle(d, OFFER_MOD) == settlement(asset)
        return d

    def key(asset):
        return None if asset[0] == "xch" else asset[1]

    XCH = ("xch", None, 0)

    def make(p, entries, fee):
        """go-chia's offer.build: entries are (asset, give, amount)."""
        receive = p["ph"]
        offer_split = sum(1 for a, g, _ in entries if a[0] == "nft" and a[2] and g)
        request_split = sum(1 for a, g, _ in entries if a[0] == "nft" and a[2] and not g)
        gives_xch = any(g and a[0] == "xch" for a, g, _ in entries)
        prices = [[amt // offer_split, settlement(a).get_tree_hash()]
                  for a, g, amt in entries if not g and a[0] != "nft" and offer_split > 0]
        required = [a for a, g, _ in entries if not g and a[0] == "nft" and a[2]]
        royalties = {}
        for a, g, amt in entries:
            if g and a[0] != "nft" and request_split > 0:
                royalties[key(a)] = [(r[1], CreateCoin(royalty_ph, uint64(amt // request_split * r[2] // 10000),
                                                       [royalty_ph])) for r in required]
        offered = []
        for a, g, _ in entries:
            if g:
                if a[0] == "xch":
                    offered += p["xch"]
                elif a[0] == "nft":
                    offered += [n["coin"] for n in p["nfts"] if n["launcher_id"] == a[1]]
                else:
                    offered += [c["coin"] for c in p["cats"] if c["asset"] == a[1]]
        requested = {key(a): [CreateCoin(receive, uint64(amt), [receive] if a[0] != "xch" else [])]
                     for a, g, amt in entries if not g}
        drivers = {key(a): driver(a) for a, _, _ in entries if a[0] != "xch"}
        notarized = Offer.notarize_payments(requested, offered)
        asserts = [a.to_program() for a in Offer.calculate_announcements(notarized, drivers)]
        for a, g, _ in entries:
            for lid, pay in royalties.get(key(a), []):
                if pay.amount > 0:
                    msg = Program.to((lid, [pay.as_condition_args()])).get_tree_hash()
                    asserts.append(Program.to([Op.ASSERT_PUZZLE_ANNOUNCEMENT,
                                               std_hash(settlement(a).get_tree_hash() + msg)]))

        def standard_send(coins, pays, fee, extra):
            conds = [[Op.CREATE_COIN, ph, amt] for ph, amt in pays]
            left = sum(c.amount for c in coins) - sum(amt for _, amt in pays) - fee
            if left > 0:
                conds.append([Op.CREATE_COIN, receive, left])
            if fee > 0:
                conds.append([Op.RESERVE_FEE, fee])
            conds += extra
            out = [CoinSpend(coins[0], sp(p["inner"]), sp(solution_for_conditions(conds)))]
            out += [CoinSpend(c, sp(p["inner"]), sp(solution_for_conditions(
                [[Op.ASSERT_CONCURRENT_SPEND, coins[0].name()]]))) for c in coins[1:]]
            return out

        def settle_cat(asset, coin, parent, solution):
            lineage = LineageProof(parent.coin.parent_coin_info, p["ph"], uint64(parent.coin.amount))
            return list(unsigned_spend_bundle_for_spendable_cats(
                CAT_MOD, [SpendableCAT(coin, asset, OFFER_MOD, solution, lineage_proof=lineage)]).coin_spends)

        spends = []
        for a, g, amt in entries:
            if not g:
                continue
            if a[0] == "nft":
                n = [n for n in p["nfts"] if n["launcher_id"] == a[1]][0]
                conds = [[Op.CREATE_COIN, OFFER_MOD_HASH, 1, [OFFER_MOD_HASH]]]
                if a[2]:
                    conds.append([-10, None, [pr for pr in prices if pr[0] * a[2] // 10000 != 0], None])
                these = [nft_coin_spend(n["coin"], st.lineage_proof_for_coinsol(n["parent"]), a[1], metadata,
                                        p["inner"], royalty_ph, a[2], conds + asserts)]
            else:
                pays = [(OFFER_MOD_HASH, amt)]
                total = sum(pay.amount for _, pay in royalties.get(key(a), []))
                if total > 0:
                    pays.append((OFFER_MOD_HASH, total))
                if a[0] == "xch":
                    these = standard_send(p["xch"], pays, fee, asserts)
                else:
                    cats = [c for c in p["cats"] if c["asset"] == a[1]]
                    conds = [[Op.CREATE_COIN, ph, x] for ph, x in pays]
                    left = sum(c["coin"].amount for c in cats) - sum(x for _, x in pays)
                    if left > 0:
                        conds.append([Op.CREATE_COIN, receive, left, [receive]])
                    conds += asserts
                    these = list(unsigned_spend_bundle_for_spendable_cats(CAT_MOD, [
                        SpendableCAT(c["coin"], a[1], p["inner"],
                                     solution_for_conditions(conds if i == 0 else []), lineage_proof=c["lineage"])
                        for i, c in enumerate(cats)]).coin_spends)
                if total > 0:
                    sol = Program.to([(lid, [pay.as_condition_args()])
                                      for lid, pay in royalties[key(a)] if pay.amount > 0])
                    ph = settlement(a).get_tree_hash()
                    for parent in list(these):
                        conds = Program.from_serialized(parent.puzzle_reveal).run(
                            Program.from_serialized(parent.solution))
                        for c in conds.as_iter():
                            if c.first().as_int() == 51 and c.at("rf").as_atom() == ph and \
                                    c.at("rrf").as_int() == total:
                                coin = Coin(parent.coin.name(), ph, uint64(total))
                                if a[0] == "xch":
                                    these.append(CoinSpend(coin, sp(OFFER_MOD), sp(sol)))
                                else:
                                    these += settle_cat(a[1], coin, parent, sol)
            if fee > 0 and not gives_xch:
                these += standard_send(p["xch"], [], fee, [[Op.ASSERT_CONCURRENT_SPEND, these[0].coin.name()]])
                fee = 0
            spends += these
        bundle = sign_bundle(spends, [p["synth"]], validate=False)
        all_drivers = {**drivers}
        return Offer(notarized, bundle, all_drivers)

    def asset_of(aid, drivers):
        if aid is None:
            return XCH
        d = drivers[aid]
        if d.type() == "CAT":
            return ("cat", aid, 0)
        tp = d.also().also()
        if tp is None:
            return ("nft", aid, 0)
        bps = tp["transfer_program"]["royalty_percentage"]
        return ("nft", aid, int.from_bytes(bps, "big") if isinstance(bps, bytes) else int(bps))

    def wallet_json(p):
        return {"xch": [coin_json(c) for c in p["xch"]],
                "cats": [{"coin": coin_json(c["coin"]), "asset_id": c["asset"].hex(),
                          "lineage": {"parent_parent_coin_info": c["lineage"].parent_name.hex(),
                                      "parent_inner_puzzle_hash": c["lineage"].inner_puzzle_hash.hex(),
                                      "parent_amount": c["lineage"].amount}} for c in p["cats"]],
                "nfts": [{"parent_spend": spend_json(n["parent"]), "coin": coin_json(n["coin"])} for n in p["nfts"]]}

    def amounts(entries, give):
        return [{"kind": a[0], "id": a[1].hex() if a[1] else None, "amount": amt}
                for a, g, amt in entries if g == give]

    trades = []
    nft1_asset, nft2_asset = ("nft", nft1["launcher_id"], 500), ("nft", nft2["launcher_id"], 300)
    for name, entries, maker_fee, taker_fee in [
        ("cat_for_xch", [(("cat", cat_a, 0), True, 300), (XCH, False, 50_000)], 7, 3),
        ("nft_for_xch", [(nft1_asset, True, 1), (XCH, False, 100_000)], 0, 0),
        ("xch_for_nft", [(XCH, True, 200_000), (nft2_asset, False, 1)], 0, 0),
        ("nft_for_cat", [(nft1_asset, True, 1), (("cat", cat_b, 0), False, 100)], 0, 0),
    ]:
        o = make(alice, entries, maker_fee)
        drivers = {key(a): driver(a) for a, _, _ in entries if a[0] != "xch"}
        o = Offer(o.requested_payments, o._bundle, drivers)
        take = [(asset_of(aid, drivers), v < 0, abs(v)) for aid, v in o.arbitrage().items() if v != 0]
        counter = make(bob, take, taker_fee)
        both = Offer.aggregate([o, Offer(counter.requested_payments, counter._bundle, drivers)])
        complete = both.to_valid_spend(arbitrage_ph=bob["ph"])
        # chia_rs validates the completed trade
        from chia_rs import validate_clvm_and_signature
        from chia.consensus.default_constants import DEFAULT_CONSTANTS as C
        validate_clvm_and_signature(SpendBundle(complete.coin_spends, complete.aggregated_signature),
                                    C.MAX_BLOCK_COST_CLVM, C, 0)
        assert Offer.from_bech32(o.to_bech32()).name() == o.name()
        trades.append({"name": name, "gives": amounts(entries, True), "wants": amounts(entries, False),
                       "maker_fee": maker_fee, "taker_fee": taker_fee, "offer": bytes(o).hex(),
                       "offer_bech32": o.to_bech32(), "counter": bytes(counter).hex(),
                       "complete": bytes(complete).hex()})

    # chia's nonce, which sorts the coins by ID
    nonce_coins = alice["xch"] + bob["xch"] + [c["coin"] for c in alice["cats"] + bob["cats"]]
    nonce = Offer.notarize_payments({None: [CreateCoin(alice["ph"], uint64(1))]}, nonce_coins)[None][0].nonce
    write("offer/testdata/vectors.json", {
        "nonce_coins": [coin_json(c) for c in nonce_coins], "nonce": nonce.hex(),
        "keys": [bytes(k).hex() for k in keys], "alice": wallet_json(alice), "bob": wallet_json(bob),
        "zdict_sha256": std_hash(zdict_for_version(6)).hex(), "trades": trades})


def did_vectors() -> None:
    """DID bundles built with chia's DIDRecoveryPuzzle in the order go-chia's
    did package writes conditions: a create (launcher and eve spend), a
    transfer, a metadata update (two spends) and an NFT assigned to the
    DID, for a DID with no recovery list and one with two recovery DIDs."""
    from chia_rs import AugSchemeMPL, CoinSpend

    from chia.types.condition_opcodes import ConditionOpcode as Op
    from chia.wallet.did_wallet.did_wallet_puzzles import DIDMetadata, DIDRecoveryPuzzle, RecoveryList
    from chia.wallet.puzzles import singleton_top_layer_v1_1 as st
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import (
        DEFAULT_HIDDEN_PUZZLE_HASH, calculate_synthetic_secret_key, puzzle_for_pk, solution_for_conditions)
    from chia.wallet.puzzles.puzzle_drivers import UnknownPuzzle

    keys = [AugSchemeMPL.key_gen(bytes([0x51 + i]) * 32) for i in range(2)]
    synth = [calculate_synthetic_secret_key(k, DEFAULT_HIDDEN_PUZZLE_HASH) for k in keys]
    inner = [puzzle_for_pk(k.get_g1()) for k in keys]
    ph = [p.get_tree_hash() for p in inner]
    royalty_ph = b32()
    nft_meta = Program.to([("u", ["https://example.com/3.png"]), ("h", b"\x0b" * 32), ("mu", []), ("lu", []),
                           ("sn", 1), ("st", 1)])

    def did_inner(launcher_id, p2, meta, recovery, num):
        return DIDRecoveryPuzzle(inner_puzzle=UnknownPuzzle(known_program=p2), self_launcher_id=launcher_id,
                                 metadata=DIDMetadata(meta), recovery_list=RecoveryList(ids=recovery),
                                 num_of_backup_ids_needed=uint64(num)).program

    def did_spend(coin, lineage, launcher_id, p2, meta, recovery, num, conds):
        puzzle = st.puzzle_for_singleton(launcher_id, did_inner(launcher_id, p2, meta, recovery, num))
        sol = st.solution_for_singleton(lineage, uint64(coin.amount), Program.to([1, solution_for_conditions(conds)]))
        return CoinSpend(coin, sp(puzzle), sp(sol))

    def recreate(spend, launcher_id, owner, new_owner, meta, new_meta, recovery, num, extra=()):
        """The spend of the DID coin that spend creates, to new_owner with
        new_meta, and the coin after it."""
        coin = nft_child(spend)
        new_inner = did_inner(launcher_id, inner[new_owner], new_meta, recovery, num).get_tree_hash()
        s = did_spend(coin, st.lineage_proof_for_coinsol(spend), launcher_id, inner[owner], meta, recovery, num,
                      [[Op.CREATE_COIN, new_inner, 1, [ph[new_owner]]], *extra])
        return s

    out = {"keys": [bytes(k).hex() for k in keys], "royalty_puzzle_hash": royalty_ph.hex()}
    for name, meta, recovery, num in [("plain", {"name": "alice"}, [], 0),
                                      ("recovery", {}, [b32(), b32()], 1)]:
        xch = Coin(b32(), ph[0], uint64(10000))
        launcher_id = Coin(xch.name(), st.SINGLETON_LAUNCHER_HASH, uint64(1)).name()
        first = did_inner(launcher_id, inner[0], meta, recovery, num)
        (create_launcher, assert_ann), launcher_spend = st.launch_conditions_and_coinsol(xch, first, [], uint64(1))
        xch_conds = [[Op.CREATE_COIN, ph[0], 10000 - 1 - 10], [Op.RESERVE_FEE, 10], create_launcher, assert_ann]
        eve = Coin(launcher_id, st.puzzle_hash_for_singleton(launcher_id, first.get_tree_hash()), uint64(1))
        eve_spend = did_spend(eve, st.lineage_proof_for_coinsol(launcher_spend), launcher_id, inner[0], meta,
                              recovery, num, [[Op.CREATE_COIN, first.get_tree_hash(), 1, [ph[0]]]])
        create = sign_bundle([CoinSpend(xch, sp(inner[0]), sp(solution_for_conditions(xch_conds))), launcher_spend,
                              eve_spend], [synth[0]])
        # key 0 sends it to key 1
        t = recreate(eve_spend, launcher_id, 0, 1, meta, meta, recovery, num)
        transfer = sign_bundle([t], [synth[0]])
        # key 1 changes the metadata, and spends the new coin to reveal it
        new_meta = {"name": "bob", "site": "https://example.com"}
        u1 = recreate(t, launcher_id, 1, 1, meta, new_meta, recovery, num)
        u2 = recreate(u1, launcher_id, 1, 1, new_meta, new_meta, recovery, num)
        update = sign_bundle([u1, u2], [synth[1]])
        # an NFT minted to key 1 is assigned to the DID, which approves it
        origin = Coin(b32(), b32(), uint64(1))
        nft_id = Coin(origin.name(), st.SINGLETON_LAUNCHER_HASH, uint64(1)).name()
        state = nft_state(nft_id, nft_meta, inner[1], royalty_ph, 200)
        _, nft_launcher_spend = st.launch_conditions_and_coinsol(origin, state, [], uint64(1))
        nft_eve = Coin(nft_id, st.puzzle_hash_for_singleton(nft_id, state.get_tree_hash()), uint64(1))
        nft_eve_spend = nft_coin_spend(nft_eve, st.lineage_proof_for_coinsol(nft_launcher_spend), nft_id, nft_meta,
                                       inner[1], royalty_ph, 200, [[Op.CREATE_COIN, ph[1], 1, [ph[1]]],
                                                                    [-10, None, [], None]])
        nft_coin = nft_child(nft_eve_spend)
        did_coin_inner = did_inner(launcher_id, inner[1], new_meta, recovery, num).get_tree_hash()
        approve = recreate(u2, launcher_id, 1, 1, new_meta, new_meta, recovery, num,
                           [[Op.CREATE_PUZZLE_ANNOUNCEMENT, nft_id]])
        assign = nft_coin_spend(nft_coin, st.lineage_proof_for_coinsol(nft_eve_spend), nft_id, nft_meta, inner[1],
                                royalty_ph, 200, [[Op.CREATE_COIN, ph[1], 1, [ph[1]]],
                                                  [-10, launcher_id, [], did_coin_inner]])
        assigned = sign_bundle([approve, assign], [synth[1]])
        out[name] = {
            "xch_coin": coin_json(xch), "launcher_id": launcher_id.hex(), "metadata": bytes(DIDMetadata(meta).as_program()).hex(),
            "new_metadata": bytes(DIDMetadata(new_meta).as_program()).hex(),
            "recovery_ids": [i.hex() for i in recovery], "num_required": num,
            "create": bytes(create).hex(), "transfer": bytes(transfer).hex(), "update": bytes(update).hex(),
            "nft_parent_spend": spend_json(nft_eve_spend), "nft_coin": coin_json(nft_coin),
            "assign": bytes(assigned).hex(), "created": coin_json(nft_child(eve_spend)),
            "transferred": coin_json(nft_child(t)), "updated": coin_json(nft_child(u2)),
            "approved": coin_json(nft_child(approve)),
        }
    write("puzzles/did/testdata/vectors.json", out)


def sim_codes() -> None:
    """sim/codes.go: chia's validation error codes, named in Go."""
    from chia.util.errors import Err

    def name(e: Err) -> str:
        return "".join(w.capitalize() for w in e.name.split("_"))

    out = ["// Code generated from chia-blockchain's chia/util/errors.py; DO NOT EDIT.", "", "package sim", "",
           "// Error codes, with the numbers and names of chia-blockchain's Err enum.", "const ("]
    out += [f"\t{name(e)} Code = {e.value}" for e in Err]
    out += [")", "", "var codeNames = map[Code]string{"]
    out += [f'\t{name(e)}: "{e.name}",' for e in Err]
    out += ["}", ""]
    path = os.path.join(REPO, "sim/codes.go")
    with open(path, "w") as f:
        f.write("\n".join(out))
    subprocess.run(["gofmt", "-w", path], check=True)


def sim_timelock_vectors() -> None:
    """Bundles of time lock conditions, coin records for their coins and a
    peak, with chia_rs's check_time_locks verdict."""
    from chia_rs import (CoinRecord, CoinSpend, G2Element, MEMPOOL_MODE, SpendBundle, check_time_locks,
                         get_flags_for_height_and_constants, validate_clvm_and_signature)

    from chia.consensus.default_constants import DEFAULT_CONSTANTS as C

    r = random.Random(12)
    ACS = Program.to(1)
    ACS_PH = ACS.get_tree_hash()
    flags = get_flags_for_height_and_constants(9_700_000, C) | MEMPOOL_MODE
    H, T = 10_000_000, 1_800_000_000
    cases = []
    while len(cases) < 1500:
        coins, css = [], []
        for _ in range(r.choice([1, 1, 2, 3])):
            coin = Coin(bytes(r.getrandbits(8) for _ in range(32)), ACS_PH, uint64(r.randint(1, 1000)))
            conds = []
            for _ in range(r.randint(0, 4)):
                op = r.choice([74, 75, 80, 81, 82, 83, 84, 85, 86, 87])
                big = op in (74, 80, 81, 84, 85)  # seconds
                if op in (74, 75):  # birth: often right
                    v = r.choice([T - r.randint(0, 5000), H - r.randint(0, 100)]) if r.random() < 0.5 else r.randint(0, 2**32 - 1)
                    v = v if big else v % 2**32
                elif op in (81, 83, 85, 87):  # absolute
                    v = (T if big else H) + r.randint(-300, 300)
                else:  # relative
                    v = r.choice([0, 1, r.randint(0, 400), 2**32 - r.randint(1, 50) if not big else 2**64 - r.randint(1, 50)])
                conds.append([op, v])
            coins.append(coin)
            css.append(CoinSpend(coin, sp(ACS), sp(Program.to(conds))))
        sb = SpendBundle(css, G2Element())
        try:
            sbc, _ = validate_clvm_and_signature(sb, C.MAX_BLOCK_COST_CLVM // 2, C, flags)[:2]
        except ValueError:
            continue
        records = {}
        for coin in coins:
            if r.random() < 0.03:
                continue  # no record: INVALID_COIN_ID
            records[coin.name()] = CoinRecord(coin, uint32(H - r.randint(0, 300)), uint32(0), False,
                                              uint64(T - r.randint(0, 6000)))
        prev, ts, nowrap = H + r.randint(-50, 50), T + r.randint(-500, 500), r.random() < 0.5
        err = check_time_locks(records, sbc, uint32(prev), uint64(ts), nowrap)
        cases.append({
            "bundle": bytes(sb).hex(), "prev_height": prev, "timestamp": ts, "nowrap": nowrap,
            "records": [{"coin_id": k.hex(), "confirmed_block_index": int(v.confirmed_block_index),
                         "timestamp": int(v.timestamp)} for k, v in records.items()],
            "error": err or 0,
        })
    write_gz("sim/testdata/timelocks.json.gz", {"flags": int(flags), "cases": cases})
    from collections import Counter
    print("timelocks:", Counter(c["error"] for c in cases).most_common())


def sim_vectors() -> None:
    """Random spend bundles of the anyone-can-spend puzzle 1, whose
    solutions are condition lists, valid and broken, with chia_rs's verdict:
    its error code, or the conditions it validated."""
    from chia_rs import (AugSchemeMPL, CoinSpend, G2Element, MEMPOOL_MODE, SpendBundle,
                         get_flags_for_height_and_constants, validate_clvm_and_signature)

    from chia.consensus.default_constants import DEFAULT_CONSTANTS as C

    from chia.util.hash import std_hash

    r = random.Random(11)
    keys = [AugSchemeMPL.key_gen(bytes([i]) * 32) for i in range(1, 4)]
    pks = [bytes(k.get_g1()) for k in keys]
    height = 9_700_000
    consensus = get_flags_for_height_and_constants(height, C)
    flags = consensus | MEMPOOL_MODE
    max_cost = C.MAX_BLOCK_COST_CLVM // 2
    ACS = Program.to(1)
    ACS_PH = ACS.get_tree_hash()
    add_data = {43: C.AGG_SIG_PARENT_ADDITIONAL_DATA, 44: C.AGG_SIG_PUZZLE_ADDITIONAL_DATA,
                45: C.AGG_SIG_AMOUNT_ADDITIONAL_DATA, 46: C.AGG_SIG_PUZZLE_AMOUNT_ADDITIONAL_DATA,
                47: C.AGG_SIG_PARENT_AMOUNT_ADDITIONAL_DATA, 48: C.AGG_SIG_PARENT_PUZZLE_ADDITIONAL_DATA,
                49: b"", 50: C.AGG_SIG_ME_ADDITIONAL_DATA}

    def amt(n: int) -> bytes:
        return Program.to(n).as_atom()

    def rb(n: int) -> bytes:
        return bytes(r.getrandbits(8) for _ in range(n))

    def num(lo: int, hi: int) -> int:
        return r.choice([0, 1, lo, hi, r.randint(lo, hi), -1, -r.randint(1, 1000)]) if r.random() < 0.3 else r.randint(lo, hi)

    def broken(v):
        """A wrong-shaped replacement for an argument."""
        return r.choice([[1, 2], b"", rb(r.choice([1, 31, 33, 47, 49])), b"\x00\x01", b"\x00", -5,
                         2**64, 2**72, b"\x80", rb(1025)])

    def make_case():
        n = r.choice([1, 1, 2, 2, 3, 4])
        coins, spends_conds = [], []
        for i in range(n):
            if i > 0 and r.random() < 0.25:
                # a child of an earlier spend, created there: ephemeral
                j = r.randrange(i)
                amount = r.randint(0, 10**6)
                coins.append(Coin(coins[j].name(), ACS_PH, uint64(amount)))
                spends_conds[j].append([51, ACS_PH, amount])
            else:
                coins.append(Coin(rb(32), ACS_PH, uint64(r.choice([0, 1, 1000, 10**12, 2**63 + 5, r.randint(0, 2**40)]))))
            spends_conds.append([])
        sigs = []
        for i, coin in enumerate(coins):
            conds = spends_conds[i]
            other = coins[r.randrange(n)]
            for _ in range(r.choice([0, 1, 2, 3, 4, 6])):
                kind = r.randrange(26)
                if kind == 0:
                    a = r.randint(0, max(0, coin.amount // 2)) if r.random() < 0.8 else num(0, 2**64 - 1)
                    c = [51, rb(32) if r.random() < 0.9 else ACS_PH, a]
                    if r.random() < 0.4:
                        c.append(r.choice([[rb(32)], [rb(33)], [], [rb(5), rb(32)], [[1, 2]], b"x"]))
                elif kind == 1:
                    c = [52, num(0, 1000)]
                elif kind in (2, 3):
                    op = r.choice([43, 44, 45, 46, 47, 48, 49, 50])
                    k = r.randrange(3)
                    msg = rb(r.choice([0, 5, 32]))
                    if op == 49 and r.random() < 0.2:
                        msg = rb(3) + C.AGG_SIG_ME_ADDITIONAL_DATA
                    c = [op, pks[k], msg]
                    if op == 50:
                        extra = bytes(coin.name())
                    elif op == 43:
                        extra = bytes(coin.parent_coin_info)
                    elif op == 44:
                        extra = bytes(coin.puzzle_hash)
                    elif op == 45:
                        extra = amt(coin.amount)
                    elif op == 46:
                        extra = bytes(coin.puzzle_hash) + amt(coin.amount)
                    elif op == 47:
                        extra = bytes(coin.parent_coin_info) + amt(coin.amount)
                    elif op == 48:
                        extra = bytes(coin.parent_coin_info) + bytes(coin.puzzle_hash)
                    else:
                        extra = b""
                    final = msg + extra + bytes(add_data[op])
                    if r.random() < 0.95:
                        sigs.append(AugSchemeMPL.sign(keys[k], final if r.random() < 0.95 else final + b"!"))
                elif kind == 4:
                    c = [60, rb(r.choice([0, 4, 32]))]
                elif kind == 5:
                    msg = rb(4)
                    spends_conds[r.randrange(n)].append([60, msg])
                    c = [61, std_hash(bytes(other.name()) + msg) if r.random() < 0.8 else rb(32)]
                elif kind == 6:
                    c = [62, rb(r.choice([0, 4, 32]))]
                elif kind == 7:
                    msg = rb(4)
                    spends_conds[r.randrange(n)].append([62, msg])
                    c = [63, std_hash(bytes(ACS_PH) + msg) if r.random() < 0.8 else rb(32)]
                elif kind == 8:
                    c = [64, other.name() if r.random() < 0.8 else rb(32)]
                elif kind == 9:
                    c = [65, ACS_PH if r.random() < 0.8 else rb(32)]
                elif kind == 10:
                    c = [70, coin.name() if r.random() < 0.8 else rb(32)]
                elif kind == 11:
                    c = [71, coin.parent_coin_info if r.random() < 0.8 else rb(32)]
                elif kind == 12:
                    c = [72, coin.puzzle_hash if r.random() < 0.8 else rb(32)]
                elif kind == 13:
                    c = [73, coin.amount if r.random() < 0.8 else num(0, 2**64)]
                elif kind == 14:
                    c = [r.choice([74, 75]), num(0, 2**33)]
                elif kind == 15:
                    c = [76]
                elif kind in (16, 17, 18):
                    op = r.choice([80, 81, 82, 83, 84, 85, 86, 87])
                    c = [op, num(0, 2**33) if r.random() < 0.3 else num(0, 10**7)]
                elif kind == 19:
                    c = [1] + [rb(3) for _ in range(r.randrange(3))]
                elif kind == 20:
                    c = [r.choice([2, 3, 53, 77, 90, 90, 0x0100, 0x01FF, r.randint(0x100, 0xFFFF), b"\x00\x33", 255,
                                   [1]])] + ([num(0, 100)] if r.random() < 0.5 else [])
                elif kind in (21, 22, 23):
                    # a message from this spend to another
                    dst = coins[r.randrange(n)]
                    smode, dmode = r.randrange(8), r.randrange(8)
                    msg = rb(r.choice([0, 3]))

                    def side(mode, c):
                        if mode == 7:
                            return [c.name()]
                        out = []
                        if mode & 4:
                            out.append(c.parent_coin_info)
                        if mode & 2:
                            out.append(c.puzzle_hash)
                        if mode & 1:
                            out.append(c.amount)
                        return out
                    c = [66, (smode << 3) | dmode, msg] + side(dmode, dst)
                    if r.random() < 0.85:
                        recv = [67, (smode << 3) | dmode, msg] + side(smode, coin)
                        spends_conds[coins.index(dst)].append(recv)
                elif kind == 24:
                    c = [r.choice([66, 67]), r.choice([64, -1, 0x3F, b"\x00\x07"]), b""]
                else:
                    c = [r.choice([51, 52, 60, 61, 64, 70, 73, 80, 83, 50])]
                if r.random() < 0.06 and len(c) > 1:
                    # break one argument, or the shape of the argument list
                    m = r.randrange(4)
                    if m == 0:
                        c[r.randrange(1, len(c))] = broken(None)
                    elif m == 1:
                        c.append(rb(2))
                    elif m == 2:
                        c = c[:-1]
                    else:
                        # an improper list: the arguments end in 7, not nil
                        tail = Program.to(7)
                        for x in reversed(c):
                            tail = Program.to((x, tail))
                        c = tail
                conds.append(c)
                if r.random() < 0.02:
                    conds.append(c)  # the same condition twice: a duplicate output for CREATE_COIN
        css = []
        for i, coin in enumerate(coins):
            sol = Program.to(spends_conds[i])
            puz = ACS
            roll = r.random()
            if roll < 0.02:
                puz = Program.to([8])  # (x) raises
            elif roll < 0.04:
                sol = Program.to(r.choice([5, (1, 7), [[51, rb(32), 1], 9]]))
            elif roll < 0.05:
                coin = Coin(coin.parent_coin_info, rb(32), coin.amount)
            css.append(CoinSpend(coin, sp(puz), sp(sol)))
        if r.random() < 0.02:
            css.append(css[0])  # a coin spent twice
        sig = AugSchemeMPL.aggregate(sigs) if sigs else G2Element()
        return SpendBundle(css, sig)

    def special_cases():
        # more CREATE_COIN cost than the mempool allows one bundle
        many = [[51, std_hash(i.to_bytes(4, "big")), 0] for i in range(3100)]
        yield SpendBundle([CoinSpend(Coin(rb(32), ACS_PH, uint64(1)), sp(ACS), sp(Program.to(many)))], G2Element())
        # just under the limit
        yield SpendBundle([CoinSpend(Coin(rb(32), ACS_PH, uint64(1)), sp(ACS), sp(Program.to(many[:3000])))],
                          G2Element())
        # more than 1024 announcements in one spend
        anns = [[60, i.to_bytes(2, "big")] for i in range(1025)]
        yield SpendBundle([CoinSpend(Coin(rb(32), ACS_PH, uint64(1)), sp(ACS), sp(Program.to(anns)))], G2Element())
        yield SpendBundle([CoinSpend(Coin(rb(32), ACS_PH, uint64(1)), sp(ACS), sp(Program.to(anns[:1024])))],
                          G2Element())

    def opt(v):
        return None if v is None else int(v)

    def verdict(sb, flags):
        try:
            sbc, _ = validate_clvm_and_signature(sb, max_cost, C, flags)[:2]
        except ValueError as e:
            return {"bundle": bytes(sb).hex(), "error": int(e.args[1])}
        return {"bundle": bytes(sb).hex(), "result": {
            "cost": sbc.cost, "execution_cost": sbc.execution_cost, "condition_cost": sbc.condition_cost,
            "reserve_fee": sbc.reserve_fee, "removal_amount": str(sbc.removal_amount),
            "addition_amount": str(sbc.addition_amount), "height_absolute": sbc.height_absolute,
            "seconds_absolute": sbc.seconds_absolute, "before_height_absolute": opt(sbc.before_height_absolute),
            "before_seconds_absolute": opt(sbc.before_seconds_absolute),
            "spends": [{
                "coin_id": bytes(s.coin_id).hex(), "height_relative": opt(s.height_relative),
                "seconds_relative": opt(s.seconds_relative), "before_height_relative": opt(s.before_height_relative),
                "before_seconds_relative": opt(s.before_seconds_relative), "birth_height": opt(s.birth_height),
                "birth_seconds": opt(s.birth_seconds), "execution_cost": s.execution_cost,
                "condition_cost": s.condition_cost,
                "create_coin": sorted([bytes(ph).hex(), int(a), (bytes(h).hex() if h is not None else None)]
                                      for ph, a, h in s.create_coin),
            } for s in sbc.spends],
        }}

    from collections import Counter

    # the mempool's rules, and consensus alone: unknown conditions and
    # loose argument lists are allowed there, and cost what they cost
    corpora = []
    for name, f, n in [("mempool", flags, 3000), ("consensus", consensus, 1500)]:
        cases = [verdict(sb, f) for sb in list(special_cases()) + [make_case() for _ in range(n)]]
        corpora.append({"name": name, "flags": int(f), "cases": cases})
        print(f"sim {name}:", Counter(c.get("error", 0) for c in cases).most_common())
    write_gz("sim/testdata/validate.json.gz", {"height": height, "max_cost": max_cost, "corpora": corpora})


def cat_singleton_vectors() -> None:
    """CATs with the everything_with_singleton TAIL (CHIP-0040): an
    issuance from XCH, a further issuance and a melt, each approved by a
    singleton whose inner puzzle is key 0's standard puzzle."""
    from chia_rs import AugSchemeMPL, CoinSpend

    from chia.types.condition_opcodes import ConditionOpcode as Op
    from chia.wallet.cat_wallet.cat_utils import CAT_MOD, SpendableCAT, construct_cat_puzzle, \
        unsigned_spend_bundle_for_spendable_cats
    from chia.wallet.lineage_proof import LineageProof
    from chia.wallet.puzzles import singleton_top_layer_v1_1 as st
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import (
        DEFAULT_HIDDEN_PUZZLE_HASH, calculate_synthetic_secret_key, puzzle_for_pk, solution_for_conditions)
    from chia_puzzles_py.programs import EVERYTHING_WITH_SINGLETON

    sk0 = AugSchemeMPL.key_gen(b"\x11" * 32)
    synth0 = calculate_synthetic_secret_key(sk0, DEFAULT_HIDDEN_PUZZLE_HASH)
    inner0 = puzzle_for_pk(sk0.get_g1())
    ph0 = inner0.get_tree_hash()

    # the singleton, a child of a singleton coin
    launcher_id = b32()
    full_ph = st.puzzle_hash_for_singleton(launcher_id, ph0)
    parent = Coin(b32(), full_ph, uint64(1))
    single = Coin(parent.name(), full_ph, uint64(1))
    lineage = LineageProof(parent.parent_coin_info, ph0, uint64(1))

    def approve(delta, cat_coin):
        sol = st.solution_for_singleton(lineage, uint64(1), solution_for_conditions(
            [[Op.CREATE_COIN, ph0, 1, [ph0]], [Op.SEND_MESSAGE, 0b010111, delta, cat_coin.name()]]))
        return CoinSpend(single, sp(st.puzzle_for_singleton(launcher_id, inner0)), sp(sol))

    struct_hash = Program.to((st.SINGLETON_MOD_HASH, (launcher_id, st.SINGLETON_LAUNCHER_HASH))).get_tree_hash()
    out = {"launcher_id": launcher_id.hex(), "singleton_parent": coin_json(parent), "cases": []}
    for nonce in [b"", b"\x01"]:
        tail = Program.from_bytes(EVERYTHING_WITH_SINGLETON).curry(st.SINGLETON_MOD_HASH, struct_hash, nonce)
        asset = tail.get_tree_hash()
        run_tail = [Op.CREATE_COIN, None, -113, tail, [ph0]]
        cat_ph = construct_cat_puzzle(CAT_MOD, asset, inner0).get_tree_hash()

        # issuance: what cat.issue builds, as in cat_vectors
        xch = Coin(b32(), ph0, uint64(10000))
        xch_conds = [[Op.CREATE_COIN, cat_ph, 1000], [Op.CREATE_COIN, ph0, 8990], [Op.RESERVE_FEE, 10]]
        eve = Coin(xch.name(), cat_ph, uint64(1000))
        inner_sol = solution_for_conditions([[Op.CREATE_COIN, ph0, 1000, [ph0]], run_tail])
        cat_spends = unsigned_spend_bundle_for_spendable_cats(
            CAT_MOD, [SpendableCAT(eve, asset, inner0, inner_sol, lineage_proof=LineageProof())]).coin_spends
        spends = [CoinSpend(xch, sp(inner0), sp(solution_for_conditions(xch_conds)))] + list(cat_spends)
        issue = sign_bundle(spends + [approve(0, eve)], [synth0])

        # a coin of the CAT whose parent was one too
        cat_parent = Coin(b32(), cat_ph, uint64(1000))
        coin = Coin(cat_parent.name(), cat_ph, uint64(1000))
        cat_lineage = LineageProof(cat_parent.parent_coin_info, ph0, uint64(1000))

        def change(delta, extra):
            sol = solution_for_conditions([[Op.CREATE_COIN, ph0, 1000 + delta, [ph0]], run_tail])
            cs = unsigned_spend_bundle_for_spendable_cats(CAT_MOD, [SpendableCAT(
                coin, asset, inner0, sol, lineage_proof=cat_lineage, extra_delta=delta)]).coin_spends
            return list(cs) + [approve(delta, coin)] + extra

        # issuing 500 more takes 500 mojos from an XCH coin
        more_xch = Coin(b32(), ph0, uint64(10000))
        more = sign_bundle(change(500, [CoinSpend(more_xch, sp(inner0), sp(solution_for_conditions(
            [[Op.CREATE_COIN, ph0, 9500]])))]), [synth0])
        # melting 300 leaves them to the farmer
        melt = sign_bundle(change(-300, []), [synth0])
        # the singleton approving another amount
        try:
            sign_bundle(list(unsigned_spend_bundle_for_spendable_cats(CAT_MOD, [SpendableCAT(
                coin, asset, inner0, solution_for_conditions([[Op.CREATE_COIN, ph0, 700, [ph0]], run_tail]),
                lineage_proof=cat_lineage, extra_delta=-300)]).coin_spends) + [approve(-200, coin)], [synth0])
            raise AssertionError("a mismatched approval validated")
        except ValueError:
            pass
        out["cases"].append({
            "nonce": nonce.hex(), "asset_id": asset.hex(), "xch_coin": coin_json(xch), "issue": bytes(issue).hex(),
            "cat_parent": coin_json(cat_parent), "more_xch_coin": coin_json(more_xch),
            "issue_more": bytes(more).hex(), "melt": bytes(melt).hex(),
        })
    write("puzzles/cat/testdata/singleton_tail.json", out)


def keys_vectors() -> None:
    """Key generation, hardened and unhardened derivation and fingerprints
    from chia_rs, and mnemonics, seeds and the keys at chia's derivation
    paths from chia-blockchain's keychain and derive_keys."""
    import hashlib

    from chia_rs import AugSchemeMPL

    from chia.util.bech32m import encode_puzzle_hash
    from chia.util.keychain import bytes_from_mnemonic, bytes_to_mnemonic, mnemonic_to_seed
    from chia.wallet import derive_keys as dk
    from chia.wallet.puzzles.p2_delegated_puzzle_or_hidden_puzzle import puzzle_for_pk

    def h(label: str, n: int) -> bytes:
        out = b""
        while len(out) < n:
            out += hashlib.sha256((label + str(len(out))).encode()).digest()
        return out[:n]

    indices = [0, 1, 7, 2**31, 2**32 - 1]
    derivations = []
    for n in [32, 33, 64, 100]:
        sk = AugSchemeMPL.key_gen(h(f"seed{n}", n))
        pk = sk.get_g1()
        derivations.append({
            "seed": h(f"seed{n}", n).hex(), "sk": bytes(sk).hex(), "fingerprint": pk.get_fingerprint(),
            "hardened": [bytes(AugSchemeMPL.derive_child_sk(sk, i)).hex() for i in indices],
            "unhardened": [bytes(AugSchemeMPL.derive_child_sk_unhardened(sk, i)).hex() for i in indices],
            "unhardened_pk": [bytes(AugSchemeMPL.derive_child_pk_unhardened(pk, i)).hex() for i in indices],
        })

    mnemonics = []
    for n in [16, 20, 24, 28, 32]:
        entropy = h(f"entropy{n}", n)
        m = bytes_to_mnemonic(entropy)
        assert bytes_from_mnemonic(m) == entropy
        seed = mnemonic_to_seed(m)
        master = AugSchemeMPL.key_gen(seed)
        mnemonics.append({"entropy": entropy.hex(), "mnemonic": m, "seed": seed.hex(),
                          "master": bytes(master).hex(), "fingerprint": master.get_g1().get_fingerprint()})

    m = mnemonics[-1]["mnemonic"]
    short = " ".join(w[:4] for w in m.split(" "))
    assert mnemonic_to_seed(short) == mnemonic_to_seed(m)
    swapped = m.split(" ")
    swapped[0], swapped[1] = swapped[1], swapped[0]
    try:
        bytes_from_mnemonic(" ".join(swapped))
        bad = None
    except ValueError:
        bad = " ".join(swapped)
    master = AugSchemeMPL.key_gen(mnemonic_to_seed(m))
    mpk = master.get_g1()
    wallet = []
    for i in [0, 1, 2, 1000]:
        u = dk.master_sk_to_wallet_sk_unhardened(master, uint32(i))
        assert u.get_g1() == dk.master_pk_to_wallet_pk_unhardened(mpk, uint32(i))
        ph = puzzle_for_pk(u.get_g1()).get_tree_hash()
        wallet.append({"index": i, "hardened": bytes(dk.master_sk_to_wallet_sk(master, uint32(i))).hex(),
                       "unhardened": bytes(u).hex(), "unhardened_pk": bytes(u.get_g1()).hex(),
                       "puzzle_hash": ph.hex(), "address": encode_puzzle_hash(ph, "xch")})
    write("keys/testdata/vectors.json", {
        "indices": indices, "derivations": derivations, "mnemonics": mnemonics,
        "short": short, "bad_checksum": bad, "wallet": wallet,
        "farmer": bytes(dk.master_sk_to_farmer_sk(master)).hex(),
        "pool": bytes(dk.master_sk_to_pool_sk(master)).hex(),
        "local": bytes(dk.master_sk_to_local_sk(master)).hex(),
        "singleton_owner_3": bytes(dk.master_sk_to_singleton_owner_sk(master, uint32(3))).hex(),
        "pool_auth_3_2": bytes(dk.master_sk_to_pooling_authentication_sk(master, uint32(3), uint32(2))).hex(),
    })


chia_vectors()
bls_vectors()
spend_bundle_vectors()
conditions_vectors()
address_vectors()
network_vectors()
puzzle_vectors()
standard_vectors()
sign_vectors()
cat_vectors()
singleton_vectors()
nft_vectors()
offer_vectors()
did_vectors()
sim_codes()
sim_vectors()
sim_timelock_vectors()
cat_singleton_vectors()
keys_vectors()
