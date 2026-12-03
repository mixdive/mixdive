# Security

## Reporting a vulnerability

Please report security problems privately, never in a public issue:

- through GitHub's private reporting: **Security → Report a vulnerability** on this repository, or
- by email to **hello@mixdive.com** with "Security" in the subject.

Include the version (`curl <your server>/health` prints it), what an attacker can do, and the steps to reproduce. We acknowledge reports within three working days and keep you informed until a fix ships. We credit reporters in the release notes unless you ask us not to.

## Supported versions

Security fixes go into the latest release. Upgrading is pulling the new image and restarting (see [Install → Upgrading](https://docs.mixdive.com/operate/install/)).

## What is in scope

The Mixdive server and its console in this repository: ingestion, authentication and sessions, the API, and the way the server stores and sends data.

Out of scope: the MongoDB, reverse proxy and host you run it on. Report their vulnerabilities to them.
