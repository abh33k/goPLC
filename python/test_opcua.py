#!/usr/bin/env python3
"""OPC UA IPC server integration test.

Connects to the goPLC IPC server's OPC UA endpoint, discovers the IPC
namespace dynamically, and tests the cmd/resp variable pattern for all
IPC operations.

Usage:
    pip install asyncua
    python test_opcua.py [--endpoint opc.tcp://localhost:4842]
"""

import argparse
import asyncio
import json
import sys

from asyncua import Client


async def find_ipc_node(client):
    """Discover the IPC node and its cmd/resp/state variable children."""
    objects = client.nodes.objects
    children = await objects.get_children()

    ipc_node = None
    for child in children:
        name = await child.read_browse_name()
        if name.Name == "IPC":
            ipc_node = child
            break

    if ipc_node is None:
        raise RuntimeError("IPC node not found under Objects")

    ipc_children = await ipc_node.get_children()
    nodes = {}
    for child in ipc_children:
        name = await child.read_browse_name()
        nodes[name.Name] = child

    def get(name):
        n = nodes.get(name)
        if n is None:
            raise RuntimeError(f"Node '{name}' not found under IPC. Available: {sorted(nodes.keys())}")
        return n

    cmd_type = get("cmd/type")
    cmd_args = get("cmd/args")
    cmd_req_id = get("cmd/req_id")
    resp_req_id = get("resp/req_id")
    resp_success = get("resp/success")
    resp_message = get("resp/message")

    state_nodes = {}
    for key, node in nodes.items():
        if key.startswith("state/"):
            state_nodes[key.replace("state/", "")] = node

    return (ipc_node, cmd_type, cmd_args, cmd_req_id,
            resp_req_id, resp_success, resp_message, state_nodes)


async def test_login(cmd_type, cmd_args, cmd_req_id, resp_req_id,
                     resp_success, resp_message, state_nodes):
    print("\n=== Login ===")
    req_id = 100
    args = {"user": "admin", "password": "pass"}
    success, msg = await call_command(
        cmd_type, cmd_args, cmd_req_id,
        resp_req_id, resp_success, resp_message,
        "login", args, req_id,
    )
    assert success, f"Login failed: {msg}"
    print(f"  PASS: {msg}")
    if "operator" in state_nodes:
        op = await state_nodes["operator"].read_value()
        print(f"  operator state = {op}")


async def test_logout(cmd_type, cmd_args, cmd_req_id, resp_req_id,
                      resp_success, resp_message, state_nodes):
    print("\n=== Logout ===")
    req_id = 101
    args = {"operator": "admin"}
    success, msg = await call_command(
        cmd_type, cmd_args, cmd_req_id,
        resp_req_id, resp_success, resp_message,
        "logout", args, req_id,
    )
    assert success, f"Logout failed: {msg}"
    print(f"  PASS: {msg}")
    if "operator" in state_nodes:
        op = await state_nodes["operator"].read_value()
        print(f"  operator cleared: {op!r}")


async def test_select_obd(cmd_type, cmd_args, cmd_req_id, resp_req_id,
                          resp_success, resp_message, state_nodes):
    print("\n=== SelectOBD ===")
    req_id = 102
    args = {"operator": "admin", "obd": "OBD-001", "workstation": "51"}
    success, msg = await call_command(
        cmd_type, cmd_args, cmd_req_id,
        resp_req_id, resp_success, resp_message,
        "selectobd", args, req_id,
    )
    assert success, f"SelectOBD failed: {msg}"
    print(f"  PASS: {msg}")
    if "obd" in state_nodes:
        obd = await state_nodes["obd"].read_value()
        print(f"  OBD = {obd}")
    if "workstation" in state_nodes:
        ws = await state_nodes["workstation"].read_value()
        print(f"  WS = {ws}")


async def test_confirm_sample(cmd_type, cmd_args, cmd_req_id, resp_req_id,
                              resp_success, resp_message, state_nodes):
    print("\n=== ConfirmSample ===")
    req_id = 103
    args = {"operator": "admin"}
    success, msg = await call_command(
        cmd_type, cmd_args, cmd_req_id,
        resp_req_id, resp_success, resp_message,
        "confirmsample", args, req_id,
    )
    assert success, f"ConfirmSample failed: {msg}"
    print(f"  PASS: {msg}")
    if "sample_confirmed" in state_nodes:
        v = await state_nodes["sample_confirmed"].read_value()
        print(f"  sample_confirmed = {v}")


async def test_prepare_print(cmd_type, cmd_args, cmd_req_id, resp_req_id,
                             resp_success, resp_message, state_nodes):
    print("\n=== PreparePrint (no Loftware) ===")
    req_id = 104
    args = {
        "operator": "admin",
        "obd": "OBD-001",
        "workstation": "51",
        "mat": "MAT-001",
        "lot": "LOT-001",
        "qty": "5",
    }
    success, msg = await call_command(
        cmd_type, cmd_args, cmd_req_id,
        resp_req_id, resp_success, resp_message,
        "prepareprint", args, req_id,
    )
    print(f"  Result: success={success}, msg={msg}")


async def test_auth_failures(cmd_type, cmd_args, cmd_req_id, resp_req_id,
                              resp_success, resp_message, state_nodes):
    print("\n=== PrintRequest (no active batch) ===")
    req_id = 105
    args = {"operator": "admin", "flag": "1"}
    success, msg = await call_command(
        cmd_type, cmd_args, cmd_req_id,
        resp_req_id, resp_success, resp_message,
        "printrequest", args, req_id,
    )
    assert not success, f"Expected failure: {msg}"
    print(f"  PASS: {msg}")

    print("\n=== VerifyLabel (no active batch) ===")
    req_id = 106
    args = {"operator": "admin", "bc2d": "CODE-001"}
    success, msg = await call_command(
        cmd_type, cmd_args, cmd_req_id,
        resp_req_id, resp_success, resp_message,
        "verifylabel", args, req_id,
    )
    assert not success, f"Expected failure: {msg}"
    print(f"  PASS: {msg}")

    print("\n=== LabelApplied (no active batch) ===")
    req_id = 107
    args = {"operator": "admin", "labelCode": "CODE-001"}
    success, msg = await call_command(
        cmd_type, cmd_args, cmd_req_id,
        resp_req_id, resp_success, resp_message,
        "labelapplied", args, req_id,
    )
    assert not success, f"Expected failure: {msg}"
    print(f"  PASS: {msg}")


async def test_unknown_command(cmd_type, cmd_args, cmd_req_id, resp_req_id,
                               resp_success, resp_message, state_nodes):
    print("\n=== Unknown Command ===")
    req_id = 108
    success, msg = await call_command(
        cmd_type, cmd_args, cmd_req_id,
        resp_req_id, resp_success, resp_message,
        "nonexistent", {}, req_id,
    )
    assert not success, "Expected failure for unknown command"
    print(f"  PASS: {msg}")


async def show_state(state_nodes):
    print("\n=== State Variables ===")
    if not state_nodes:
        print("  (none)")
        return
    for name, node in sorted(state_nodes.items()):
        try:
            val = await node.read_value()
            print(f"  {name}: {val!r}")
        except Exception as e:
            print(f"  {name}: ERROR: {e}")


async def browse_ipc(ipc_node):
    print("\n=== IPC Namespace ===")
    await print_tree(ipc_node, indent=2)


async def print_tree(node, indent=0):
    prefix = " " * indent
    name = await node.read_browse_name()
    print(f"{prefix}{name.Name}")
    try:
        children = await node.get_children()
        for child in children:
            await print_tree(child, indent + 2)
    except Exception:
        pass


async def call_command(cmd_type, cmd_args, cmd_req_id,
                       resp_req_id, resp_success, resp_message,
                       command, args_dict, req_id):
    args_json = json.dumps(args_dict) if args_dict else ""
    await cmd_type.write_value(command)
    await cmd_args.write_value(args_json)
    await cmd_req_id.write_value(req_id)
    await asyncio.sleep(0.05)
    for _ in range(200):
        await asyncio.sleep(0.01)
        rid = await resp_req_id.read_value()
        if rid == req_id:
            success = await resp_success.read_value()
            message = await resp_message.read_value()
            return success, message
    return False, "TIMEOUT: no response within 2s"


async def main():
    parser = argparse.ArgumentParser(description="Test goPLC IPC OPC UA server")
    parser.add_argument("--endpoint", default="opc.tcp://localhost:4842",
                        help="OPC UA endpoint URL")
    args = parser.parse_args()

    print(f"Connecting to {args.endpoint} ...")
    async with Client(url=args.endpoint) as client:
        print("Connected!")

        (ipc_node, cmd_type, cmd_args, cmd_req_id,
         resp_req_id, resp_success, resp_message,
         state_nodes) = await find_ipc_node(client)

        await browse_ipc(ipc_node)

        await test_login(cmd_type, cmd_args, cmd_req_id,
                         resp_req_id, resp_success, resp_message, state_nodes)
        await test_select_obd(cmd_type, cmd_args, cmd_req_id,
                              resp_req_id, resp_success, resp_message, state_nodes)
        await test_confirm_sample(cmd_type, cmd_args, cmd_req_id,
                                  resp_req_id, resp_success, resp_message, state_nodes)
        await test_prepare_print(cmd_type, cmd_args, cmd_req_id,
                                 resp_req_id, resp_success, resp_message, state_nodes)
        await test_auth_failures(cmd_type, cmd_args, cmd_req_id,
                                  resp_req_id, resp_success, resp_message, state_nodes)
        await test_unknown_command(cmd_type, cmd_args, cmd_req_id,
                                   resp_req_id, resp_success, resp_message, state_nodes)
        await test_logout(cmd_type, cmd_args, cmd_req_id,
                          resp_req_id, resp_success, resp_message, state_nodes)
        await show_state(state_nodes)

    print("\n=== All tests completed ===")


if __name__ == "__main__":
    asyncio.run(main())
