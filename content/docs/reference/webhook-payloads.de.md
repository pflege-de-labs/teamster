---
title: Webhook-Nutzdaten
weight: 4
---

Die Endpunkte, die Nachrichten empfangen: wie sie authentifizieren, welche Körper sie annehmen und
was sie antworten.

## Endpunkte {#endpoints}

| Methode und Pfad | Authentifizierung | Körper | Geroutet |
| --- | --- | --- | --- |
| `POST /webhook/alertmanager` | `Authorization: Bearer <token>` | [Alertmanager](#alertmanager) | ja |
| `POST /webhook/universal` | `Authorization: Bearer <token>` | [Universell](#universal) | ja |
| `GET /webhook/broadcasts/{id}` | `Authorization: Bearer <token>` | — | nein, siehe [Status einer Rundsendung](#broadcast-status) |
| `POST /teamsv2/{team}/{channel}/{token}` | Das Token im Pfad | [Teams V2](#teams-v2) | ja, über die verknüpfte Route des Endpunkts |
| `POST /bot/messages` | Signiertes Bot-Framework-Token | Bot-Framework-Activity | — |
| `GET /healthz` | keine | — | — |
| `GET /readyz` | keine | — | — |

`/bot/messages` wird nur registriert, wenn der Bot konfiguriert ist. Microsoft ruft ihn auf. Er ist
kein Endpunkt für Absender. Sein Körper ist auf 256 KiB begrenzt.

`/healthz` antwortet `200 ok`, solange der Prozess läuft. `/readyz` antwortet `200 ok` oder `503`
mit `shutting down` oder `database unreachable`. Beide akzeptieren `GET` und `HEAD`.

Jede Antwort trägt einen Header `X-Request-ID`. Dieselbe ID wird als `request_id` protokolliert.

## Authentifizierung {#authentication}

`/webhook/alertmanager`, `/webhook/universal` und `/webhook/broadcasts/{id}` akzeptieren beide
Arten von Token.

| Token | Herkunft | Bereich |
| --- | --- | --- |
| Ausgestelltes Zugriffstoken, `tst_` und 64 Hexadezimalziffern | `/admin/tokens` oder `POST /api/tokens` | Die Webhooks, die es nennt, und nur, solange sein Ersteller sie noch verwenden darf. Nennt Personen, soweit seine Nachrichtenstufe und sein Ersteller es erlauben. Ohne Bereich, wenn es ausgestellt wurde, bevor es Bereiche gab, und nennt dann niemanden. |
| `webhook.token` | Konfiguration, `TEAMSTER_WEBHOOK_TOKEN` | Beide Webhooks. Nennt niemanden. |

| Header | Status |
| --- | --- |
| `Authorization: Bearer <token>` | Aktuell. Groß- und Kleinschreibung des Schemas spielt keine Rolle. |
| `X-Teamster-Token: <token>` | Veraltet. Wird nur gelesen, wenn kein Header `Authorization: Bearer` vorhanden ist. |

Basic Auth wird nicht akzeptiert. Ohne `webhook.token` und ohne ausgestelltes Token wird jede
Anfrage abgewiesen.

Ein Teams-V2-Endpunkt authentifiziert allein über das Token aus 64 Hexadezimalziffern in seiner
URL. Gespeichert wird davon nur ein Digest.

## Alertmanager {#alertmanager}

Die [Webhook-Nutzdaten von Alertmanager](https://prometheus.io/docs/alerting/latest/configuration/#webhook_config),
Version 4. Eine Benachrichtigung wird zu einem Ereignis, gleich wie viele Alarme sie gruppiert.
Gelesen werden diese Felder; alle anderen werden ignoriert.

| Feld | Wird zu |
| --- | --- |
| `groupKey` | `.Event.Key`, als SHA-256 über `alertmanager` und den Gruppenschlüssel, und `.Event.Alertmanager.GroupKey` |
| `status` | `.Event.State`: `firing` wird `open`, `resolved` wird `closed`, alles andere bleibt leer |
| `commonLabels` | `.Event.Labels`, worauf Routen selektieren, und `.Event.Alertmanager.CommonLabels` |
| `receiver` | `.Event.Alertmanager.Receiver` |
| `groupLabels` | `.Event.Alertmanager.GroupLabels` |
| `commonAnnotations` | `.Event.Alertmanager.CommonAnnotations` |
| `externalURL` | `.Event.Alertmanager.ExternalURL` |
| `alerts` | `.Event.Alertmanager.Alerts` |
| `alerts[0].annotations`, `startsAt`, `endsAt`, `generatorURL` | `.Event.Alertmanager.Annotations`, `StartsAt`, `EndsAt`, `GeneratorURL`, nur wenn `alerts` genau einen Alarm enthält |

Wenn ein Feld fehlt:

| Fehlt | Teamster verwendet |
| --- | --- |
| `groupKey` | Einen abgeleiteten Schlüssel, siehe [Schlüssel](#keys). |
| `status` | `firing`, wenn ein Alarm feuert, sonst `resolved`, es sei denn, ein Alarm meldet einen anderen Status. |
| `commonLabels` | Die Labels, die alle Alarme gemeinsam haben. |
| `alerts` oder eine leere Liste | Nichts: Die Anfrage wird mit `200` beantwortet, zugestellt wird nichts. |

Ein Label `teamster_recipient`, das nicht alle Alarme gemeinsam haben, fehlt in `commonLabels`.
Teamster führt dann die Werte von `teamster_recipient` aus allen Alarmen im Label des Ereignisses
zusammen, sodass eine adressierte Route alle erreicht, die die Gruppe nennt.

Hat Teamster die Benachrichtigung zugestellt, schließt es außerdem die Karte, die ein Release bis
0.11.0 für diesen Alarm allein gepostet hat. Das gilt für jeden als `resolved` gemeldeten Alarm.
Scheitert das, wird es protokolliert, und die Anfrage schlägt nicht fehl.

## Universell {#universal}

Ein JSON-Objekt. Jedes Feld ist optional.

| Feld | Typ | Bedeutung |
| --- | --- | --- |
| `key` | String | Kennzeichnet das Ereignis über mehrere Posts hinweg. Wird abgeleitet, wenn er fehlt, siehe [Schlüssel](#keys). |
| `state` | String | `open`, `closed` oder nicht vorhanden. Alles andere wird mit `400` abgewiesen. |
| `labels` | Objekt aus Strings | Worauf Routen selektieren. |
| `attributes` | Objekt aus Strings | Freitext für Vorlagen. In die Ereignis-Stichproben gehen nur die Schlüssel ein. |
| `time` | String, RFC 3339 | Wann das Ereignis begann. |
| `url` | String | Woher das Ereignis stammt. |
| `recipients` | Array aus Strings | Personen, an die eine adressierte Route zustellt: UPNs, E-Mail-Adressen oder Entra-Objekt-IDs. |
| `broadcast` | Boolean | `true` sendet im Hintergrund an alle, die der Bot erreichen kann. Zusammen mit `recipients`, `teamster_recipient` oder `state` mit `400` abgewiesen. Siehe [Eine Nachricht an alle senden](../../guides/broadcasts/). |
| `title` | String | Wird unverändert gesendet, wenn die Route keine Vorlage hat. |
| `text` | String, Markdown | Wird bereinigt gesendet, wenn die Route keine Vorlage hat. |
| `card` | Objekt, Adaptive Card | Wird unverändert gesendet, wenn die Route keine Vorlage hat. |

| `state` | Zustellung |
| --- | --- |
| `open` | Wird verfolgt. Eine Wiederholung mit demselben `key` aktualisiert die gesendete Nachricht. |
| `closed` | Schließt, was ein `open` mit demselben `key` gesendet hat. Braucht keine Empfänger. |
| nicht vorhanden | Wird einmal zugestellt und nicht verfolgt. Ein erneuter Versuch stellt erneut zu. |

```json
{
  "key": "optional-stable-id",
  "state": "open",
  "labels": {"alertname": "HighCPU", "severity": "critical"},
  "attributes": {"summary": "CPU spiking"},
  "time": "2025-12-07T20:07:00Z",
  "url": "https://grafana.example/d/cpu",
  "recipients": ["alex.example@example.com"]
}
```

Nutzdaten aus der Zeit, bevor Ereignisse die Alarme ablösten, verwendeten `status`,
`fingerprint`, `annotations`, `starts_at`, `ends_at` und `generator`. Diese Felder werden nicht
mehr gelesen.

## Labels, die Teamster liest {#labels-teamster-reads}

| Label | Gesetzt von | Bedeutung |
| --- | --- | --- |
| `teamster_source` | Teamster | Der Webhook, an dem das Ereignis ankam: `alertmanager`, `universal` oder `teamsv2`. Ein vom Absender gesetzter Wert wird überschrieben. |
| `teamster_receiver` | Teamster | Der Alertmanager-`receiver` nach seinem letzten `/`. Nur an `/webhook/alertmanager` gesetzt, ohne Receiver nicht vorhanden. Ein vom Absender gesetzter Wert wird überschrieben. |
| `teamster_team`, `teamster_channel` | Teamster | Die URL-Segmente einer Teams-V2-Nachricht. An jedem anderen Webhook werden sie aus den Labels eines Absenders entfernt. |
| `teamster_recipient` | Dem Absender | Personen, an die eine adressierte Route zustellt, durch Kommas getrennt. Wird nur verwendet, wenn die Nutzdaten kein `recipients` enthalten. |

Empfänger werden von Leerraum befreit und ohne Rücksicht auf Groß- und Kleinschreibung
dedupliziert. Eine Nachricht darf höchstens `webhook.max-recipients` Personen nennen.

Eine Nachricht, die Personen nennt, braucht ein Token, dessen Nachrichtenstufe das erlaubt, gleich
welche Route sie trifft. Die ganze Anfrage wird geprüft, bevor irgendetwas zugestellt wird. Siehe
[Ein Token Personen nennen lassen](../../guides/webhook-tokens/#let-a-token-name-people). Eine
Rundsendung braucht die Nachrichtenstufe `everyone`.

## Schlüssel {#keys}

Hat ein Ereignis keinen Schlüssel, leitet Teamster einen als SHA-256 ab über:

| Quelle | Gehasht |
| --- | --- |
| Alertmanager | `alertmanager`, `generatorURL` und `startsAt` einer Gruppe mit einem Alarm, die Labels des Ereignisses nach Schlüssel sortiert |
| Universell | `universal`, `url`, `time`, die Labels nach Schlüssel sortiert und, falls vorhanden, die Empfänger |

## Antworten {#responses}

Für `/webhook/alertmanager` und `/webhook/universal`. Fehlerkörper haben die Form
`{"error": "<message>"}`.

| Status | Körper | Bedeutung |
| --- | --- | --- |
| `200` | `{"status": "ok"}` | Jede Zustellung war erfolgreich. |
| `200` | `{"status": "partial", "delivered": <n>, "undelivered": [...]}` | Einige Personen sind nicht erreichbar, und ein erneuter Versuch ändert daran nichts. |
| `202` | `{"status": "accepted", "broadcast": {...}, "status_url": "/webhook/broadcasts/<id>", "delivered": <n>}` | Nur universell: Eine Rundsendung wurde in die Warteschlange gestellt. `broadcast` ist ihr [Status](#broadcast-status); `delivered` zählt die Kanäle und verknüpften Chats, die während der Anfrage erreicht wurden, und `undelivered` folgt, wenn einige nicht erreicht wurden. |
| `400` | `{"error": "invalid JSON"}` | Der Körper ist nicht das erwartete JSON, auch bei einer fehlerhaften Zeitangabe. |
| `400` | `{"error": "unknown state …"}` | Nur universell: `state` ist weder `open` noch `closed` noch fehlt es. |
| `400` | `{"error": "the message names more recipients than webhook.max-recipients allows: …"}` | Zu viele Empfänger. |
| `400` | `{"error": "a broadcast goes to everyone: drop recipients and the teamster_recipient label"}` | Eine Rundsendung, die zusätzlich Personen nennt. |
| `400` | `{"error": "a broadcast is delivered once: drop state"}` | Eine Rundsendung mit `state`. |
| `401` | leer, mit `WWW-Authenticate: Bearer realm="webhook"` | Kein Token oder ein Token, das Teamster nicht kennt. |
| `403` | `{"error": "the token's scope, or its creator, does not allow this webhook"}` | Ein Token mit Bereich für einen Webhook, den es nicht nennt oder den sein Ersteller nicht mehr verwenden darf. |
| `403` | `{"error": "this token may not name recipients: …"}` | Die Nachricht nennt Personen, und das Token darf das nicht: keine Nachrichtenstufe, `webhook.token`, ein Token von vor 0.11.0 oder ein Ersteller, der keine Personen mehr anschreiben darf. Nichts wurde zugestellt. |
| `403` | `{"error": "this token may only name its creator as a recipient"}` | Ein **nur mich**-Token hat jemand anderen genannt, oder die Objekt-ID seines Erstellers ist nicht bekannt. Nichts wurde zugestellt. |
| `403` | `{"error": "this token may not broadcast: it needs the message level everyone"}` | Eine Rundsendung von einem Token unterhalb von `everyone` oder von einem, dessen Ersteller diese Stufe nicht mehr hat. Nichts wurde zugestellt. |
| `405` | leer | Kein `POST`. |
| `422` | `{"status": "undelivered", "delivered": 0, "undelivered": [...]}` | Niemand war erreichbar, oder eine Rundsendung traf keine Route, die an Personen zustellt. |
| `502` | `{"error": "bad gateway", "request_id": "<id>"}` | Etwas, das sich wieder einrenken kann, ist fehlgeschlagen: keine Route, eine Vorlage, die Datenbank, Teams. Erneut versuchen. |
| `503` | `{"error": "cannot check the token right now"}` | Die Datenbank hat auf die Token-Abfrage nicht geantwortet. Erneut versuchen. |

Ein `502` wegen eines fehlenden Bots nennt diesen statt `bad gateway`.

Jeder Eintrag von `undelivered`:

| Feld | Enthält |
| --- | --- |
| `recipient` | Die Adresse so, wie der Absender sie angegeben hat. Leer bei `no-recipient`. |
| `reason` | Einer der Gründe unten. |

| Grund | Bedeutung |
| --- | --- |
| `invalid-address` | Die Adresse ist weder UPN noch E-Mail-Adresse noch Objekt-ID. |
| `unknown-recipient` | Niemand im Verzeichnis hat diese Adresse. |
| `ambiguous-address` | Mehr als ein Benutzer trägt diese E-Mail-Adresse oder diesen Alias. |
| `ineligible` | Kein aktiviertes Mitglied des Mandanten: ein Gast, ein deaktiviertes Konto oder jemand, der ausgeschieden ist. |
| `not-installed` | Die Teams-App ist für diese Person nicht installiert. |
| `no-recipient` | Die Route stellt an Personen zu, und die Nachricht hat keine genannt. |
| `blocked` | Die Person hat den Bot blockiert oder entfernt. |
| `no-addressed-route` | Eine Rundsendung traf keine Route, die an Personen zustellt. Nichts wurde gesendet. |

## Status einer Rundsendung {#broadcast-status}

`GET /webhook/broadcasts/{id}` antwortet einem Token des Erstellers der Rundsendung, das den
universellen Webhook in seinem Bereich hat. `GET /api/broadcasts` liefert einer angemeldeten Person
eine Liste derselben Objekte: ihre eigenen, für Administratoren die aller.

| Feld | Enthält |
| --- | --- |
| `id` | Die ID der Rundsendung. |
| `requested_by` | Das Subject des Token-Erstellers. |
| `token_name` | Das Token, mit dem sie gesendet wurde. |
| `requested_at` | Wann sie angenommen wurde. |
| `state` | `requested`, `running`, `done` oder `failed`. |
| `started_at`, `heartbeat_at`, `finished_at` | Wann sie begann, zuletzt Fortschritt festhielt und endete. Fehlen, solange nicht gesetzt. |
| `total` | Alle, die sie erreicht, gezählt beim Start des Laufs. |
| `delivered` | Personen, die sie erreicht hat. |
| `unreachable` | Personen, die den Bot blockiert oder entfernt haben. |
| `failed` | Personen, bei denen der Versand fehlschlug. Wird nicht wiederholt. |
| `last_error` | Warum eine Rundsendung mit `failed` abgebrochen ist. Fehlt sonst. |

| Status | Bedeutung |
| --- | --- |
| `200` | Die Rundsendung. |
| `401` | Kein Token oder ein Token, das Teamster nicht kennt. |
| `403` | Der Bereich des Tokens oder sein Ersteller erlaubt den universellen Webhook nicht. |
| `404` | Keine solche Rundsendung, oder sie gehört einem anderen Ersteller. Beendete Rundsendungen werden 30 Tage aufbewahrt. |
| `405` | Kein `GET`. |

## Teams V2 {#teams-v2}

Die Körper, die ein Webhook von Microsoft Teams Workflows annimmt. Die Form wird am Körper
erkannt.

| Form | Erkannt an | Zugestellt als |
| --- | --- | --- |
| MessageCard | `"@type": "MessageCard"` oder einem von `themeColor`, `sections`, `potentialAction` | Eine Adaptive Card. Nur `OpenUri`-Aktionen bleiben erhalten. `themeColor` wird zu einem Container-Stil. |
| Nachricht mit Anhängen | `attachments` | Jeder Anhang vom Typ `application/vnd.microsoft.card.adaptive`, unverändert weitergeleitet. |
| Text | Einem nicht leeren `text` | Text, bereinigt. |

```json
{
  "type": "message",
  "attachments": [
    {
      "contentType": "application/vnd.microsoft.card.adaptive",
      "content": {"type": "AdaptiveCard", "version": "1.4", "body": []}
    }
  ]
}
```

| Pfadsegment | Regel |
| --- | --- |
| `{team}`, `{channel}` | Kleinbuchstaben, Ziffern und Bindestriche, 1 bis 64 Zeichen, kein Bindestrich am Anfang oder Ende. Groß- und Kleinschreibung wird beim Abgleich ignoriert. |
| `{token}` | Das Token des Endpunkts, einmal angezeigt, wenn er angelegt oder das Token erneuert wird. |

Antworten. Fehlerkörper haben die Form `{"error": "<message>"}`.

| Status | Bedeutung |
| --- | --- |
| `200` | `{"status": "ok"}`: Jede Zustellung war erfolgreich, oder der Endpunkt hat keine verknüpfte Route und hat direkt gepostet. |
| `200` | `{"status": "partial", "delivered": <n>, "undelivered": [...]}`: Einige Zustellungen wurden nicht zugestellt, wie im [Bericht des universellen Webhooks](#responses). |
| `422` | `{"status": "undelivered", "delivered": 0, "undelivered": [...]}`: Keine Zustellung war erfolgreich. |
| `400` | Kein JSON, oder weder Text noch Adaptive Card. |
| `401` | `invalid token`. |
| `404` | `unknown endpoint`: Kein Endpunkt hat dieses Team und diesen Kanal, oder der Pfad ist unvollständig. |
| `405` | Kein `POST`. Trägt `Allow: POST`. |
| `413` | `payload too large`: Der Körper ist größer als 128 KiB. |
| `502` | Teams, die Datenbank oder eine Vorlage ist fehlgeschlagen, oder eine Zustellung ist mit einem Fehler fehlgeschlagen. Ein erneuter Versuch kann die erfolgreichen Zustellungen wiederholen. |

Nichts wird verfolgt. Eine Teams-V2-Nachricht wird nie aktualisiert oder geschlossen.

## Siehe auch {#see-also}

* [Alarme aus Alertmanager senden](../../guides/alertmanager/)
* [Ereignisse über den universellen Webhook senden](../../guides/universal-webhook/)
* [Einen Absender von einem Teams-Workflows-Webhook umziehen](../../guides/teams-v2-webhook/)
* [Einen Webhook-Absender authentifizieren](../../guides/webhook-tokens/)
* [Vorlagendaten](../template-data/)
