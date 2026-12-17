# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""What the IMS lab accepts as proof that a call passed the Application Server, or did not.

It needs neither Docker nor PyHSS, so its tests run anywhere. The lab mounts it into the container "runner", next to the
Diameter codec of PyHSS. The long name keeps it apart from the modules of PyHSS.

As a program it creates the directory of a run and prints it: robotelos_ims_lab_proof.py <results> <name>
"""

from pathlib import Path
import re
import socket
import struct
import sys
from typing import NamedTuple


HEALTH_ADDRESS = "127.0.0.1:8091"
COUNTER = "robotelos_ims_as_messages_total"
# The product counts an answer without a direction. It can also be a late repeat of an earlier answer.
ANSWER = ("forwarded_response", "unknown")
LATE_ANSWER = ("dropped_via", "unknown")


def new_run(results, name):
    """Creates the directory of one run. An existing one is refused: an old file must not pass as evidence of a new run."""
    if re.fullmatch(r"[A-Za-z0-9][A-Za-z0-9._-]*", name) is None:
        raise RuntimeError(f"{name!r} cannot be the name of a run: use letters, digits, dot, underscore and hyphen")
    run = Path(results) / name
    try:
        run.mkdir()
    except FileExistsError:
        raise RuntimeError(f"{run} exists already: every run needs a directory of its own") from None
    return run


class TraceFiles(NamedTuple):
    errors: Path
    messages: Path


def trace_files(run, phone):
    """Names the two traces that one SIPp process writes."""
    files = TraceFiles(run / f"{phone}-errors.log", run / f"{phone}-messages.log")
    for file in files:
        if file.exists():
            raise RuntimeError(f"{file} exists already: it belongs to another call")
    return files


def check_fresh(subscribers):
    """Refuses a lab that a proof has used. subscribers is the answer of PyHSS to /ims_subscriber/list."""
    if not isinstance(subscribers, list):
        raise RuntimeError(f"PyHSS did not list its subscribers: {subscribers!r}")
    if subscribers:
        raise RuntimeError(
            f"this lab has {len(subscribers)} subscribers already, and a proof needs a fresh one. Reset it with "
            "'docker compose -f deploy/ims-lab/compose.yaml down --volumes', or a lab for spoken calls with "
            "'docker compose -f deploy/ims-lab/compose.yaml -f deploy/ims-lab/compose.speech.yaml down --volumes' "
            "(and the same -p), then start it again")


def as_address(uri):
    """Returns host and port of the Application Server address in the filter rule."""
    match = re.fullmatch(r"sip:([A-Za-z0-9.-]+):([0-9]+)", uri)
    if match is None:
        raise RuntimeError(f"{uri} is not of the form sip:host:port")
    return match[1], int(match[2])


def as_settings(uri, lab_ip, scscf_ip, domain, host=None):
    """Returns the environment of the product. host replaces the host of uri, so that the product refuses every route."""
    own_host, port = as_address(uri)
    return {
        "ROBOTELOS_IMS_AS_LISTEN": f"{lab_ip}:{port}",
        "ROBOTELOS_IMS_AS_HOST": host or own_host,
        "ROBOTELOS_IMS_AS_PEERS": f"scscf.{domain}={scscf_ip}:6060",
        "ROBOTELOS_IMS_AS_INSECURE_UDP": "true",
        "ROBOTELOS_IMS_AS_HEALTH_LISTEN": HEALTH_ADDRESS,
        "ROBOTELOS_IMS_AS_DRAIN": "0s",
    }


def describe_counters(before, after):
    """Returns one line for each counter. after is None when the server did not answer any more."""
    if after is None:
        return "The counters after the call could not be read.\n" + "".join(
            f"{' '.join(key)}: {before[key]} -> ?\n" for key in sorted(before))
    lines = [f"{' '.join(key)}: {before.get(key, 0)} -> {after.get(key, 0)}\n" for key in sorted(before | after)]
    return "".join(lines) or "The server counted nothing.\n"


def parse_counters(text):
    """Reads /metrics into {(result, direction, method): count}."""
    if f"# TYPE {COUNTER} counter" not in text.splitlines():
        raise RuntimeError(f"/metrics does not describe {COUNTER}")
    counters = {}
    for line in text.splitlines():
        if not line.startswith(COUNTER):
            continue
        match = re.fullmatch(
            COUNTER + r'\{result="([a-z0-9_]+)",direction="([a-z]+)",method="([A-Za-z]+)"\} ([0-9]+)', line)
        if match is None or match.groups()[:3] in counters:
            raise RuntimeError(f"unexpected counter line: {line}")
        counters[match.groups()[:3]] = int(match[4])
    return counters


def settled(read, clock, sleep, quiet=1.0, limit=20.0):
    """Returns the counters after they have not changed for quiet seconds."""
    start = clock()
    counters, since = read(), start
    while clock() - since < quiet:
        if clock() - start >= limit:
            raise RuntimeError(f"the counters did not come to rest within {limit:g} s")
        sleep(0.1)
        latest = read()
        if latest != counters:
            counters, since = latest, clock()
    return counters


def risen(before, after):
    """Returns the counters that rose."""
    for key, count in before.items():
        if after.get(key, 0) < count:
            raise RuntimeError(f"the counter {key} fell from {count} to {after.get(key, 0)}")
    return {key for key, count in after.items() if count > before.get(key, 0)}


def check_setups(rose, expected, ignored):
    """Compares the (result, direction) pairs of the INVITEs. Repeats over UDP may raise a counter by more than one."""
    pairs = {(result, direction) for result, direction, method in rose if method == "INVITE"} - ignored
    if pairs != expected:
        raise RuntimeError(f"call setups were counted as {sorted(pairs)}, expected {sorted(expected)}")


def check_passed(before, after, direction):
    """The server passed the call on for this side of the call only, and an answer came back through it."""
    rose = risen(before, after)
    check_setups(rose, {("forwarded_request", direction)}, {ANSWER})
    if (*ANSWER, "INVITE") not in rose:
        raise RuntimeError("no answer came back through the Application Server")


def check_not_asked(before, after):
    """The server saw no call setup, and dropped no request before it read the method."""
    rose = risen(before, after)
    check_setups(rose, set(), {ANSWER})
    dropped = {result for result, _, _ in rose} & {"dropped_untrusted", "dropped_malformed"}
    if dropped:
        raise RuntimeError(f"the Application Server dropped a request: {sorted(dropped)}")


def check_refused(before, after):
    """The server answered 500 and did not pass the call on. Its ACK shows that the core received the 500."""
    rose = risen(before, after)
    check_setups(rose, {("answered_500", "originating")}, {ANSWER, LATE_ANSWER})
    if not any(result == "dropped_own_ack" and method == "ACK" for result, _, method in rose):
        raise RuntimeError("dropped_own_ack did not rise for an ACK: nothing shows that the core received the 500")


def check_exactly(rose, expected):
    """The server counted these messages and no other. Numbers do not decide: a repeat over UDP raises them."""
    if not any(method == "INVITE" for _, _, method in rose):
        raise RuntimeError("the proof is missing: the Application Server counted no INVITE")
    if more := rose - expected:
        raise RuntimeError(f"the Application Server counted more than it should: {', '.join(sorted(map(' '.join, more)))}")
    if missing := expected - rose:
        raise RuntimeError(f"the Application Server did not count {', '.join(sorted(map(' '.join, missing)))}")


def check_setup_only(before, after, directions):
    """The server passed on the INVITE for these sides of an answered call and its answers, and saw nothing after that."""
    check_exactly(risen(before, after),
                  {("forwarded_request", direction, "INVITE") for direction in directions} | {(*ANSWER, "INVITE")})


def check_cancelled(before, after, direction):
    """Until the final answer the server is on the way of the call, so the CANCEL and the ACK of the 487 pass it too.

    Both have no P-Served-User, so the product counts them without a direction.
    """
    check_exactly(risen(before, after), {
        ("forwarded_request", direction, "INVITE"), (*ANSWER, "INVITE"),
        ("forwarded_request", "unknown", "CANCEL"), (*ANSWER, "CANCEL"),
        ("forwarded_request", "unknown", "ACK"),
    })


def headers(message):
    """Returns the headers of a SIP message as (lower-case name, value), with folded lines joined."""
    head = re.split(r"\r?\n\r?\n", message, maxsplit=1)[0]
    lines = re.sub(r"\r?\n[ \t]+", " ", head).splitlines()[1:]
    return [(name.strip().lower(), value.strip()) for name, _, value in (line.partition(":") for line in lines)]


def is_of_call(message, token):
    # The caller's Call-ID is "<token>-<call number>@<address>".
    return any(name in ("call-id", "i") and value.startswith(f"{token}-") for name, value in headers(message))


def received(trace, start):
    """Returns the messages that SIPp received and that begin with start, from its message trace."""
    parts = re.split(r"^-{47} .*\r?\n\S+ (?:control )?message (received|sent) \[[0-9]+\] bytes:\r?\n\r?\n",
                     trace, flags=re.MULTILINE)
    return [message for action, message in zip(parts[1::2], parts[2::2])
            if action == "received" and message.startswith(start)]


def received_requests(trace, token, method):
    return [message for message in received(trace, f"{method} ") if is_of_call(message, token)]


def vias_of(message, host, port):
    """Returns the Via entries of host and port."""
    entry = re.compile(rf"SIP/2\.0/UDP[ \t]+{re.escape(host)}:{port}[ \t]*(?:;.*)?", re.IGNORECASE)
    return [part.strip() for name, value in headers(message) if name in ("via", "v") for part in value.split(",")
            if entry.fullmatch(part.strip())]


def has_via(message, host, port):
    return bool(vias_of(message, host, port))


def check_callee(trace, token, hosts, port, through):
    """Every INVITE of this call at the phone has a Via of the server (through), or none has."""
    invites = received_requests(trace, token, "INVITE")
    if not invites:
        raise RuntimeError("the callee's trace holds no INVITE of this call")
    for message in invites:
        for host in hosts:
            if has_via(message, host, port) != through:
                raise RuntimeError(f"an INVITE at the callee has {'no' if through else 'a'} Via of {host}:{port}")


def check_rings_once(trace, token, host, port, passes):
    """The phone received one INVITE of any call. It passed the server this often, each time with a branch of its own.

    The callee's phone uses TCP, so a second INVITE is never a repeat of the transport.
    """
    if not received_requests(trace, token, "INVITE"):
        raise RuntimeError("the callee's trace holds no INVITE of this call")
    invites = received(trace, "INVITE ")
    if len(invites) != 1:
        raise RuntimeError(f"the callee received {len(invites)} INVITEs, so it rang more than once")
    vias = vias_of(invites[0], host, port)
    branches = {match[1].lower() for via in vias if (match := re.search(r";\s*branch=([^;\s]+)", via, re.IGNORECASE))}
    if not len(vias) == len(branches) == passes:
        raise RuntimeError(f"the INVITE passed the Application Server {len(vias)} times with {len(branches)} different "
                           f"branches, expected {passes}")


def check_direct(trace, token, method, host, port):
    """The request reached this phone, and on a way without the server."""
    requests = received_requests(trace, token, method)
    if not requests:
        raise RuntimeError(f"the trace of the receiver holds no {method} of this call")
    if any(has_via(request, host, port) for request in requests):
        raise RuntimeError(f"a received {method} has a Via of {host}:{port}")


def check_stopped_ringing(trace, token):
    if not received_requests(trace, token, "CANCEL"):
        raise RuntimeError("the callee's trace has no CANCEL of this call: the phone rings on")


def describe_server_error(callee_trace, caller_trace, token, host, port):
    """Says what the core did after the callee answered 5xx. That is the work of the core and not of our server, so it judges neither.

    It fails only when the call is no evidence at all.
    """
    through = [has_via(invite, host, port) for invite in received_requests(callee_trace, token, "INVITE")]
    if not any(through):
        raise RuntimeError("the proof is missing: no INVITE came to the callee through the Application Server")
    final = [message.split(" ")[1] for message in received(caller_trace, "SIP/2.0 ")
             if is_of_call(message, token) and re.match(r"SIP/2\.0 [2-6]", message)
             and any(name == "cseq" and value.split()[-1] == "INVITE" for name, value in headers(message))]
    if not final:
        raise RuntimeError("the caller received no final answer")
    ways = ", ".join(f"{number}. {'through the Application Server' if way else 'without it'}"
                     for number, way in enumerate(through, start=1))
    return (f"the callee received {len(through)} INVITE{'s' if len(through) > 1 else ''} ({ways}), "
            f"and the caller received {final[0]}")


class Datagram(NamedTuple):
    source: str
    destination: str
    cut: bool  # the first fragment of a longer datagram
    text: str


def read_udp(packet, port):
    """Reads an IPv4 packet. Returns None unless it is UDP to this port. A later fragment has no port to look at."""
    if len(packet) < 20 or packet[0] >> 4 != 4 or packet[9] != 17:
        return None
    start = (packet[0] & 0x0F) * 4
    fragment = struct.unpack_from("!H", packet, 6)[0]
    if fragment & 0x1FFF or len(packet) < start + 8 or struct.unpack_from("!H", packet, start + 2)[0] != port:
        return None
    return Datagram(".".join(map(str, packet[12:16])), ".".join(map(str, packet[16:20])), bool(fragment & 0x2000),
                    packet[start + 8:].decode("utf-8", errors="replace"))


def datagram_text(datagram):
    cut = " (first fragment)" if datagram.cut else ""
    return f"{datagram.source} -> {datagram.destination}{cut}\n{datagram.text}\n"


def check_captured(datagrams, token, source, destination):
    """The core (source) sent the INVITE of this call to the address of the server (destination)."""
    invites = [d for d in datagrams
               if (d.source, d.destination) == (source, destination) and d.text.startswith("INVITE ")]
    if any(is_of_call(d.text, token) for d in invites):
        return
    if not invites:
        raise RuntimeError(f"the capture holds no INVITE from {source} to {destination}")
    if any(d.cut and not any(name in ("call-id", "i") for name, _ in headers(d.text)) for d in invites):
        raise RuntimeError("the first fragment of a captured INVITE does not hold its Call-ID")
    raise RuntimeError("the capture holds only an INVITE of another call")


def listener_inodes(table, table6, host, port):
    """Returns the inodes of the sockets that listen where a bind to host and port would meet them.

    table and table6 are /proc/net/tcp and /proc/net/tcp6. Their addresses are 32-bit words in the order of the machine.
    """
    wanted = {socket.inet_aton(host), bytes(4), bytes(16), bytes(10) + b"\xff\xff" + socket.inet_aton(host)}
    inodes = set()
    for line in (*table.splitlines(), *table6.splitlines()):
        fields = line.split()
        if len(fields) < 10 or fields[3] != "0A":  # TCP_LISTEN
            continue
        address, local_port = fields[1].split(":")
        words = (int(address[at:at + 8], 16) for at in range(0, len(address), 8))
        if int(local_port, 16) == port and b"".join(struct.pack("=I", word) for word in words) in wanted:
            inodes.add(fields[9])
    return inodes


def socket_inodes(links):
    """Returns the inodes of the sockets among the targets of /proc/<pid>/fd."""
    return {match[1] for link in links if (match := re.fullmatch(r"socket:\[([0-9]+)\]", link))}


def check_port_free(listening, where):
    if listening:
        raise RuntimeError(f"{where} is needed for the callee, but another process listens there")


def wait_for_listener(listening, own, status, where, clock, sleep, limit=5.0):
    """Returns when the callee itself listens. It only looks: it neither binds the port nor connects to it.

    listening returns the inodes of the listeners, own those of the callee's sockets, and status its exit status or None.
    """
    start = clock()
    while True:
        found = listening()
        if found & own():
            return
        if (ended := status()) is not None:
            raise RuntimeError(f"the callee (SIPp) ended with status {ended} before it listened on {where}")
        if found:
            raise RuntimeError(f"another process listens on {where}, not the callee")
        if clock() - start >= limit:
            raise RuntimeError(f"the callee (SIPp) did not listen on {where} within {limit:.0f} s")
        sleep(0.05)


if __name__ == "__main__":
    print(new_run(*sys.argv[1:]))
