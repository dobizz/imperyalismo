# Alerts by email

What players can choose is in [gameplay.md](../design/gameplay.md#alerts), and how it works in [architecture.md](../design/architecture.md#alerts-by-email). Notifications in the browser need no setup.

## Set up a mail server

Emails are off until `SMTP_ADDR` is set. Until then the log says `an alert email was not sent` for each, and the account page tells players that the server does not send emails yet.

| Variable | Value |
| --- | --- |
| `SMTP_ADDR` | Host and port, for example `smtp.example:587`. The server must offer STARTTLS. Port 465, which is encrypted from the start, does not work |
| `SMTP_USERNAME`, `SMTP_PASSWORD` | Leave them out if the server needs none |
| `MAIL_FROM` | The sender, for example `Imperyalismo <alerts@play.example>` |

The game server does not start if `SMTP_ADDR` has no port or `MAIL_FROM` is no address. It does not try to connect until there is something to send. Keep the password in `.env` or the deployment's secret store, never in the repository.

Before real players get emails:

1. Choose a provider, and set SPF, DKIM and DMARC for the domain of `MAIL_FROM`, or most emails end up as spam.
2. Set `PUBLIC_URL` to the public address. The links in the emails begin with it.
3. Read replies and bounces to `MAIL_FROM`, or use an address that says that nobody does.

## Try it on your computer

Run any program that catches mail on a local port, and set `SMTP_ADDR=127.0.0.1:1025` and `MAIL_FROM=Imperyalismo <alerts@localhost>` in `.env`. On the same computer the connection need not be encrypted. The local users have addresses such as `alice@example.com`, so never point a local server at a real mail server.

## When something is wrong

| Sign | Meaning |
| --- | --- |
| Log `alert email not sent` | The error says at which step. The address is never in it. That email is lost, and nothing else is sent for 5 minutes unless only the address was refused |
| Log `looking for alerts` with `works=false` | The database or a match does not answer. Nothing is lost |
| `alert_messages_total{outcome="failed"}` rises | The same as the first line |

If a player gets no emails, look at this in order: a match is open in some tab of theirs, quiet hours, 10 emails in 24 hours, no address (most Microsoft accounts have none, see [identity.md](identity.md)), a suspension.
