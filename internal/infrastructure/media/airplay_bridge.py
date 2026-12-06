#!/usr/bin/env python3
"""Small, line-oriented pyatv RAOP bridge used by the Domus Go driver.

Only the RAOP protocol is selected. Pairing credentials are stored in the
service user's FileStorage and are never passed on command-line arguments.
"""
import asyncio
import json
import os
import sys
from typing import Any, Optional

import pyatv
from pyatv.const import Protocol
from pyatv.storage.file_storage import FileStorage


def emit(value: dict[str, Any]) -> None:
    sys.stdout.write(json.dumps(value, separators=(",", ":")) + "\n")
    sys.stdout.flush()


async def storage_for(loop: asyncio.AbstractEventLoop) -> FileStorage:
    filename = os.environ.get(
        "DOMUS_MEDIA_AIRPLAY_STORAGE",
        os.path.join(os.path.expanduser("~"), ".pyatv.conf"),
    )
    storage = FileStorage(filename, loop)
    await storage.load()
    return storage


def service_details(config: Any) -> tuple[bool, bool]:
    service = config.get_service(Protocol.RAOP)
    if service is None:
        return False, True
    pairing = getattr(service, "pairing", None)
    credentials = getattr(service, "credentials", None)
    required = str(pairing).lower().endswith("mandatory") and not credentials
    return required, False


async def scan_configs(
    loop: asyncio.AbstractEventLoop,
    storage: FileStorage,
    host: Optional[str] = None,
    timeout: int = 8,
) -> list[Any]:
    """Scan all Bonjour services once; pyatv chooses protocols from the result."""
    kwargs: dict[str, Any] = {
        "loop": loop,
        "timeout": timeout,
        "storage": storage,
    }
    if host:
        kwargs["hosts"] = [host]
    return await pyatv.scan(**kwargs)


async def scan_devices(loop: asyncio.AbstractEventLoop, storage: FileStorage, host: Optional[str]) -> list[dict[str, Any]]:
    # HomePod mini advertises RAOP for audio. Scan all services and then select
    # configurations that expose RAOP, rather than restricting the Bonjour scan.
    configs = await scan_configs(loop, storage, host, timeout=8)
    devices: list[dict[str, Any]] = []
    for config in configs:
        service = config.get_service(Protocol.RAOP)
        if service is None:
            continue
        required, _ = service_details(config)
        address = str(config.address)
        devices.append({
            "name": config.name or address,
            "device_id": config.identifier,
            "endpoint": address,
            "pairing_required": required,
            "paired": bool(getattr(service, "credentials", None)),
        })
    await storage.save()
    return devices


async def pair_device(loop: asyncio.AbstractEventLoop, storage: FileStorage, host: str, pin: Optional[str]) -> None:
    configs = await scan_configs(loop, storage, host, timeout=8)
    config = next((candidate for candidate in configs if str(candidate.address) == host), None)
    if config is None:
        raise RuntimeError("no RAOP receiver found at the requested LAN address")
    pairing = await pyatv.pair(config, Protocol.RAOP, loop, storage=storage)
    try:
        await pairing.begin()
        if pairing.device_provides_pin and not pin:
            raise RuntimeError("the AirPlay receiver displays a PIN; enter it to finish pairing")
        pairing.pin(pin)
        await pairing.finish()
        if not pairing.has_paired:
            raise RuntimeError("AirPlay RAOP pairing did not complete successfully")
    finally:
        await pairing.close()
    await storage.save()


async def connect(loop: asyncio.AbstractEventLoop, storage: FileStorage, host: str) -> Any:
    # Avoid scanning twice: a second short scan can lose an mDNS response that
    # was already present in the first scan, especially for HomePod speakers.
    configs = await scan_configs(loop, storage, host, timeout=8)
    config = next((candidate for candidate in configs if str(candidate.address) == host), None)
    if config is None:
        raise RuntimeError("no RAOP receiver found at the requested LAN address")
    required, missing = service_details(config)
    if missing:
        raise RuntimeError("device does not expose the RAOP service")
    if required:
        raise RuntimeError("RAOP pairing is required; run the Domus AirPlay pairing wizard first")
    return await pyatv.connect(config, loop, protocol=Protocol.RAOP, storage=storage)


async def close_device(device: Any) -> None:
    if device is None:
        return
    try:
        result = device.close()
        if hasattr(result, "__await__"):
            await result
    except Exception:
        pass


async def handle(request: dict[str, Any], stdin_reader: asyncio.StreamReader) -> None:
    action = str(request.get("action", ""))
    host = str(request.get("host", "")).strip()
    loop = asyncio.get_running_loop()
    storage = await storage_for(loop)

    if action == "scan":
        devices = await scan_devices(loop, storage, None)
        emit({"ok": True, "devices": devices})
        return

    if not host:
        raise RuntimeError("RAOP host is required")

    if action == "pair":
        pin = str(request.get("pin", "")).strip() or None
        await pair_device(loop, storage, host, pin)
        emit({"ok": True, "paired": True})
        return

    if action == "probe":
        device = await connect(loop, storage, host)
        try:
            volume = device.audio.volume
            emit({
                "ok": True,
                "volume": None if volume is None else float(volume) / 100.0,
                "capabilities": ["play", "stop", "volume", "status"],
            })
        finally:
            await close_device(device)
        return

    if action == "volume":
        level = float(request.get("volume", 0.5))
        if not 0 <= level <= 1:
            raise RuntimeError("volume must be between 0 and 1")
        device = await connect(loop, storage, host)
        try:
            await device.audio.set_volume(level * 100.0)
            volume = device.audio.volume
            emit({
                "ok": True,
                "volume": level if volume is None else float(volume) / 100.0,
                "capabilities": ["play", "stop", "volume", "status"],
            })
        finally:
            await close_device(device)
        return

    if action != "play":
        raise RuntimeError("unsupported RAOP action")

    media_url = str(request.get("url", "")).strip()
    if not media_url.startswith(("http://", "https://")):
        raise RuntimeError("RAOP streaming requires an HTTP(S) media URL")
    device = await connect(loop, storage, host)
    stream_task = asyncio.create_task(device.stream.stream_file(media_url))
    await asyncio.sleep(0.35)
    if stream_task.done():
        error = stream_task.exception()
        if error is not None:
            await close_device(device)
            raise RuntimeError("RAOP stream failed to start: " + str(error))
        await close_device(device)
        emit({"ok": True, "finished": True, "capabilities": ["play", "stop", "volume", "status"]})
        return

    volume = device.audio.volume
    emit({
        "ok": True,
        "volume": None if volume is None else float(volume) / 100.0,
        "capabilities": ["play", "stop", "volume", "status"],
    })
    try:
        while not stream_task.done():
            read_task = asyncio.create_task(stdin_reader.readline())
            done, _ = await asyncio.wait(
                {stream_task, read_task},
                return_when=asyncio.FIRST_COMPLETED,
            )
            if stream_task in done:
                error = stream_task.exception()
                if error is not None:
                    emit({"ok": False, "error": "RAOP stream ended: " + str(error)})
                else:
                    emit({"ok": True, "event": "finished"})
                read_task.cancel()
                break
            raw_bytes = read_task.result()
            if raw_bytes == b"":
                break
            command = json.loads(raw_bytes.decode("utf-8"))
            name = command.get("command")
            if name == "stop":
                try:
                    await device.remote_control.stop()
                except Exception:
                    # RAOP stream cancellation is the reliable stop primitive
                    # for receivers that do not expose remote_control.stop().
                    pass
                stream_task.cancel()
                emit({"ok": True, "state": "stopped"})
                break
            if name == "status":
                current = device.audio.volume
                emit({
                    "ok": True,
                    "state": "playing",
                    "volume": None if current is None else float(current) / 100.0,
                })
                continue
            if name == "volume":
                level = float(command.get("volume", 0.5))
                if not 0 <= level <= 1:
                    raise RuntimeError("volume must be between 0 and 1")
                await device.audio.set_volume(level * 100.0)
                current = device.audio.volume
                emit({
                    "ok": True,
                    "volume": level if current is None else float(current) / 100.0,
                })
                continue
            raise RuntimeError("unsupported RAOP session command")
    finally:
        if not stream_task.done():
            stream_task.cancel()
        try:
            await stream_task
        except (asyncio.CancelledError, Exception):
            pass
        await close_device(device)


async def main() -> None:
    loop = asyncio.get_running_loop()
    stdin_reader = asyncio.StreamReader()
    stdin_protocol = asyncio.StreamReaderProtocol(stdin_reader)
    stdin_transport, _ = await loop.connect_read_pipe(lambda: stdin_protocol, sys.stdin.buffer)
    try:
        line = await stdin_reader.readline()
        if not line:
            raise RuntimeError("request was not provided")
        request = json.loads(line.decode("utf-8"))
        await handle(request, stdin_reader)
    finally:
        stdin_transport.close()


if __name__ == "__main__":
    try:
        asyncio.run(main())
    except Exception as error:
        emit({"ok": False, "error": str(error)})
        sys.exit(1)
