"""Generates go-chia's test vectors with chia-blockchain.

Usage: python gen_vectors.py CHIA_BLOCKCHAIN_CHECKOUT GO_CHIA_REPO

It needs a Python environment with chia-blockchain's dependencies
(chia_rs, clvm, ...). The vectors were generated with chia-blockchain
ee31a4c (2026-12-03) and chia_rs 0.55.
"""

import json
import os
import random
import sys

sys.path.insert(0, sys.argv[1])
REPO = sys.argv[2]

from chia.types.blockchain_format.program import Program  # noqa: E402
from chia_rs import Coin  # noqa: E402
from chia_rs.sized_bytes import bytes32  # noqa: E402
from chia_rs.sized_ints import uint64  # noqa: E402

rng = random.Random(7)


def b32() -> bytes32:
    return bytes32(bytes(rng.getrandbits(8) for _ in range(32)))


def write(rel: str, data: object) -> None:
    path = os.path.join(REPO, rel)
    os.makedirs(os.path.dirname(path), exist_ok=True)
    with open(path, "w") as f:
        json.dump(data, f, indent=1)
        f.write("\n")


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


def network_vectors() -> None:
    from chia.consensus.default_constants import DEFAULT_CONSTANTS as C

    names = ["ME", "PARENT", "PUZZLE", "AMOUNT", "PUZZLE_AMOUNT", "PARENT_AMOUNT", "PARENT_PUZZLE"]
    write("network/testdata/mainnet.json",
          {n: getattr(C, f"AGG_SIG_{n}_ADDITIONAL_DATA").hex() for n in names})


def puzzle_vectors() -> None:
    import chia_puzzles_py.programs as p

    names = ["P2_DELEGATED_PUZZLE_OR_HIDDEN_PUZZLE", "CAT_PUZZLE", "EVERYTHING_WITH_SIGNATURE", "GENESIS_BY_COIN_ID",
             "DELEGATED_TAIL", "SINGLETON_TOP_LAYER_V1_1", "SINGLETON_LAUNCHER", "P2_SINGLETON", "SETTLEMENT_PAYMENT"]
    write("puzzles/testdata/hashes.json", {n: getattr(p, n + "_HASH").hex() for n in names})


chia_vectors()
bls_vectors()
spend_bundle_vectors()
conditions_vectors()
address_vectors()
network_vectors()
puzzle_vectors()
