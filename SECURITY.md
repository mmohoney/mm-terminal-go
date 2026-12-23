# Security

Do not post vulnerability details, credentials or logs in a public issue. Contact the repository owner through the contact options on their GitHub profile and share details privately.

The client stores a session token and, by default, the password encrypted with Windows DPAPI under `%APPDATA%\tc`. Anything that runs as your Windows user can read them. `/set password off` stops saving the password and forgets it in memory, so you are asked again after the session expires. Treat a stolen `session.bin` as a leaked password and change it.
