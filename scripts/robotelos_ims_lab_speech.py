# SPDX-FileCopyrightText: 2026 Robotelos contributors
# SPDX-License-Identifier: Apache-2.0

"""The files of the spoken call in the IMS lab: for the two phones, the Application Server and Asterisk, the room.

Like the proof rules it needs neither Docker nor PyHSS, so its tests run anywhere. deploy/ims-lab/compose.speech.yaml
mounts the files at /speech.
"""

from dataclasses import dataclass, field
import ipaddress
import json
import os
import re
import shlex

DIRECTORY = "/speech"
ARI_USER = "phone-lab"
ARI_PORT = 8088

HTTP_CONF = """\
[general]
enabled = yes
bindaddr = 127.0.0.1
bindport = {port}
"""

ARI_CONF = """\
[general]
enabled = yes
[{user}]
type = user
read_only = no
password = {password}
"""

# The P-CSCF sends large requests over TCP. Only its calls are taken.
PJSIP_CONF = """\
[udp]
type = transport
protocol = udp
bind = {room}
[tcp]
type = transport
protocol = tcp
bind = {room}
[core]
type = endpoint
context = robotelos-lab
disallow = all
allow = ulaw
direct_media = no
timers = no
[core-identify]
type = identify
endpoint = core
match = {pcscf_ip}
"""

# voice/cmd/phone-caller waits for the callers in this Stasis application.
EXTENSIONS_CONF = """\
[robotelos-lab]
exten => _X.,1,Answer()
same => n,Stasis(robotelos-lab)
same => n,Hangup()
"""


def check(value, pattern, name):
    """Refuses a value that could add a line or a setting to a file."""
    if re.fullmatch(pattern, value) is None:
        raise RuntimeError(f"{name} has an unexpected value: {value!r}")


def check_address(value, name):
    try:
        ipaddress.IPv4Address(value)
    except ValueError:
        raise RuntimeError(f"{name} is not an IPv4 address: {value!r}") from None


def shell_lines(values):
    return "".join(f"{name}={shlex.quote(value)}\n" for name, value in values.items())


@dataclass(frozen=True)
class SpokenCall:
    """What the preparation knows after the registrations of user, other and room: (IMSI, port, Service-Route) of each."""

    domain: str
    runner_ip: str
    pcscf_ip: str
    run: str
    registered: dict
    as_settings: dict
    password: str = field(repr=False)

    def __post_init__(self):
        check_address(self.runner_ip, "runner_ip")
        check_address(self.pcscf_ip, "pcscf_ip")
        check(self.domain, r"[A-Za-z0-9.-]+", "domain")
        check(self.run, r"/[^\x00-\x1f\x7f]+", "run")
        if set(self.registered) != {"user", "other", "room"}:
            raise RuntimeError(f"the spoken call needs user, other and room, not {sorted(self.registered)}")
        for name, (imsi, port, route) in self.registered.items():
            check(imsi, r"[0-9]{15}", f"the IMSI of {name}")
            if not 0 < port < 65536:
                raise RuntimeError(f"the port of {name} has an unexpected value: {port}")
            check(route, r"<sip:[^\x00-\x1f\x7f]+>", f"the route of {name}")
        for name, value in self.as_settings.items():
            if re.fullmatch(r"[A-Z][A-Z0-9_]*", name) is None:
                raise RuntimeError(f"{name!r} is not a name of a setting")
            check(value, r"[^\x00-\x1f\x7f]*", name)
        if re.fullmatch(r"[0-9a-f]{64}", self.password) is None:
            raise RuntimeError("the password of the room is not 64 hexadecimal digits")

    def phone(self, name):
        imsi, port, route = self.registered[name]
        return {"identity": f"sip:{imsi}@{self.domain}", "address": f"{self.runner_ip}:{port}", "route": route}

    def files(self):
        """Returns the text of each file by its name below DIRECTORY."""
        room_imsi, room_port, _ = self.registered["room"]
        return {
            "phones.json": json.dumps({
                "proxy": f"{self.pcscf_ip}:5060",
                "room": f"sip:{room_imsi}@{self.domain}",
                "user": self.phone("user"),
                "other": self.phone("other"),
            }),
            "phone.env": shell_lines({
                "ROBOTELOS_PHONE_FILE": f"{DIRECTORY}/phones.json",
                "ROBOTELOS_PHONE_ARI": f"http://127.0.0.1:{ARI_PORT}/ari",
                "ROBOTELOS_PHONE_ARI_USER": ARI_USER,
                "ROBOTELOS_PHONE_ARI_PASSWORD": self.password,
                "ROBOTELOS_PHONE_RECORDINGS": f"{self.run}/recordings",
            }),
            "ims-as.env": shell_lines(self.as_settings),
            "asterisk/http.conf": HTTP_CONF.format(port=ARI_PORT),
            "asterisk/ari.conf": ARI_CONF.format(user=ARI_USER, password=self.password),
            "asterisk/pjsip.conf": PJSIP_CONF.format(room=f"{self.runner_ip}:{room_port}", pcscf_ip=self.pcscf_ip),
            "asterisk/extensions.conf": EXTENSIONS_CONF,
        }

    def write(self, directory):
        """Writes the files so that only the owner reads them. It replaces those of an earlier lab."""
        for name, text in self.files().items():
            file = directory / name
            file.parent.mkdir(parents=True, exist_ok=True)
            file.unlink(missing_ok=True)  # an old file would keep its mode
            with os.fdopen(os.open(file, os.O_WRONLY | os.O_CREAT | os.O_EXCL, 0o600), "w", encoding="utf-8") as out:
                out.write(text)
