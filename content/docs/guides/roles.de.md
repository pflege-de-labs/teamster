---
title: Rollen und Zugriff verwalten
weight: 19
---

Geben Sie Personen eine Rolle und fassen Sie sie in Gruppen zusammen. Lassen Sie sie die Webhooks
verwenden, teilen Sie einzelne Datensätze mit ihnen, und beschränken Sie eine Rolle auf bestimmte
Teams und Kanäle.

Wie Rollen, Eigentümer und Cedar-Richtlinien zusammenspielen, erklärt
[Eigentum und Freigabe](../../concepts/ownership/). Diese Seite enthält die Aufgaben.

## Jemandem eine Rolle geben {#give-someone-a-role}

Rollen kommen aus Ihrem Identitätsanbieter, eins zu eins nach Namen. Weisen Sie eine Anbieterrolle
namens `admin`, `editor` oder `viewer` zu, und der Benutzer hat diese Rolle bei seiner nächsten
Anmeldung.

| Rolle | Darf |
| --- | --- |
| `admin` (**Administrator**) | Alles, auch alles, was spätere Releases hinzufügen |
| `editor` (**Bearbeiter**) | Die Konfiguration lesen und ändern |
| `viewer` (**Betrachter**) | Sie lesen und den eigenen Chat verknüpfen oder die Verknüpfung aufheben |

Ein Benutzer mit mehreren Rollen hat alle davon. Ein Benutzer ohne eine der drei bekommt
`auth.default-role`. Das kann `admin`, `editor`, `viewer` oder leer für keinen Zugriff sein. Siehe
[Anmeldung einrichten](../signing-in/#decide-what-a-user-without-a-role-gets).

Die Rolle wird bei der Anmeldung festgelegt. Eine Änderung beim Anbieter gilt, sobald sich die
Person das nächste Mal anmeldet.

### Eigene Rolle definieren {#define-a-role-of-your-own}

Eine Rolle mit einem anderen Namen, zum Beispiel `auditor`, erreicht Teamster unter ihrem eigenen
Namen und gewährt nichts, bis eine Cedar-Richtlinie sie nennt. Die Richtlinien sind in das Binary
eingebettet, in
[`internal/authz/policies.cedar`](https://github.com/pflege-de-labs/teamster/blob/main/internal/authz/policies.cedar).
Eine eigene Rolle heißt also, dort eine Richtlinie für `Role::"auditor"` hinzuzufügen und Teamster
zu bauen. Richtlinien hinzuzufügen ist unbedenklich. Wer `admin`, `editor` oder `viewer` entfernt
oder umbenennt, macht die Verwaltungsoberfläche unbrauchbar.

## Prüfen, wer was darf {#check-who-may-do-what}

* **Zugriff → Zugriffsübersicht** (**/admin/access**) erscheint in der Seitenleiste für
  Administratoren und für alle, die eine Berechtigung nennt, direkt oder über eine Gruppe,
  Anbietergruppe oder Rolle. Wer einen Datensatz anlegt, wird sein Eigentümer und hat damit eine
  solche Berechtigung. Außer der Rolle Administrator darf keine Rolle teilen (`share`). Ein
  Bearbeiter, der nichts besitzt und keine Berechtigung hat, sieht daher weder den Menüeintrag noch
  die Seite. Dort [teilen sie mehrere Datensätze auf einmal](#share-several-records-at-once).
  **Berechtigungen, die Sie ändern dürfen** listet die Berechtigungen auf den Datensätzen, die sie
  teilen dürfen. Der Name jedes Datensatzes verlinkt auf ihn.
* Administratoren sehen dort außerdem, wer an die Webhooks senden darf und wer Personen anschreiben
  darf. Sie sehen außerdem jede Berechtigung unter **Alle Berechtigungen**, **Wer darf?** und die
  **Geltenden Richtlinien**. **Wer darf?** stellt zwei Fragen, je eine pro Reiter, und jede Antwort
  nennt ihre Gründe.
  * **Wer darf …?** nimmt eine Aktion und eine Ressource. Die Aktionsliste bietet nur Aktionen an,
    die zur Ressource passen. `create` gehört nicht dazu. Optional grenzen Sie auf einen Benutzer,
    eine Gruppe, eine Anbietergruppe oder eine Rolle ein. Die Antwort listet jeden angemeldeten,
    nicht deaktivierten Benutzer, der darf, jeweils mit den Gründen: **direkt**, **Gruppe X**,
    **Anbietergruppe X** oder **Rolle X**. Die entscheidenden Richtlinien stehen eingeklappt unter
    **Richtlinien**, den Text einer Richtlinie klappen Sie unter ihrem Namen auf. Wer sich noch
    nicht angemeldet hat, steht nicht in der Liste. Ab 5000 Benutzern sagt die Seite, dass sie nur
    die ersten gefragt hat. Die Seite benennt eine Aktion, die nicht zur Ressource passt, als
    solche. Ältere Links mit `subject=`, `type=` und `id=` funktionieren weiterhin.
  * **Was darf …?** nimmt einen Benutzer, eine Gruppe, eine Anbietergruppe oder eine Rolle, oder
    **Nicht aufgeführte Person**. Sie zeigt jeden Datensatz, auf dem der Empfänger handeln darf, mit
    `r w d a s` (oder **Eigentümer**, wie in [der Mehrfachauswahl](#share-several-records-at-once))
    und den Gründen. Danach zeigt sie seine Webhook- und Nachrichtenstufe mit ihren Gründen und was
    seine Rollen auf ganzen Sammlungen erlauben. Ein Name, den niemand kennt, ergibt **Unter diesem
    Namen ist nichts bekannt.**
* **Mein Zugriff** im Kontomenü (**/admin/me**) zeigt jedem die eigenen Rollen, Gruppen, Webhooks
  und **Wen Sie anschreiben dürfen**. **Mit Ihnen geteilt** listet jeden mit ihm geteilten
  Datensatz. Jeder Eintrag hat einen Link, die Aktionen und **Über** wen: sich selbst, eine Gruppe,
  eine Anbietergruppe oder eine Rolle. Darunter sagt je Rolle eine Zeile, was sie auf allen
  Datensätzen einer Art erlaubt. Die zugrunde liegenden Cedar-Richtlinien stehen unter **Die
  zugrunde liegenden Richtlinien anzeigen**.

Eine verweigerte Anfrage ist ein `403`, das die Rolle und die Ressource nennt.

## Personen in Gruppen zusammenfassen {#collect-people-in-groups}

Gruppen unter **/admin/groups** fassen Benutzer, andere Gruppen und die Gruppen zusammen, die Ihr
Identitätsanbieter in `auth.groups-claim` (Standard `groups`) nennt. Bearbeiter legen Gruppen an
und ändern sie, sehen können sie alle. Gruppen lassen sich verschachteln, aber keine Gruppe kann
sich selbst enthalten.

Die Seite einer Gruppe hat drei Abschnitte: **Mitglieder**, **Was diese Gruppe darf** und **Wer
diese Gruppe verwalten darf**. Die Cedar-ID der Gruppe steht unter **Technische Details**.

Auf der Seite einer Gruppe bietet **Mitglied hinzufügen** eine Liste von Benutzern, Gruppen und
Anbietergruppen, jeweils mit einem Kennzeichen für die Art. Durch Tippen suchen Sie nach Name,
E-Mail oder ID. Die Liste beginnt mit den ersten 200 angemeldeten Benutzern. Bei mehr Benutzern
durchsucht die Eingabe von mindestens zwei Zeichen alle. Eine Anbietergruppe, mit der sich noch
niemand angemeldet hat, steht nicht darin: Öffnen Sie **Nicht aufgeführte Person**, wählen Sie die
Art und geben Sie ihren Namen ein. Die Mitgliederliste zeigt Namen, daneben die ID.

Berechtigungen auf Datensätze und Webhook-Stufen lassen sich einer Gruppe genauso erteilen wie einem
Benutzer. Teamster hält jede Änderung einer Mitgliedschaft in derselben Transaktion im
[Änderungsprotokoll](../audit-trail/) fest.

**Was diese Gruppe darf** listet die Datensätze, auf denen die Gruppe handeln darf und die Sie lesen
dürfen, mit den Aktionen und dem Grund. Der Grund ist **direkt**, wenn eine Berechtigung die Gruppe
nennt. Bei geerbtem Zugriff ist es die Gruppe, von der er kommt, etwa **Gruppe it-admins**.
Administratoren sehen darunter außerdem die Webhook-Stufe und die Nachrichtenstufe der Gruppe, mit
ihren Gründen. **Entziehen** erscheint nur bei dem, was die Gruppe selbst hat, nie bei Geerbtem. Um
geerbten Zugriff zu ändern, ändern Sie die Gruppe, von der er kommt. Wo Sie einen Datensatz teilen
dürfen, bearbeiten Sie die direkte Berechtigung an Ort und Stelle. **Dieser Gruppe Zugriff auf
weitere Einträge geben…** öffnet [die Mehrfachauswahl](#share-several-records-at-once) mit der
Gruppe bereits gewählt.

```bash
# Gruppe anlegen, dann eine Anbietergruppe hinzufügen
curl -u <admin-user>:<admin-password> -X POST http://localhost:8080/api/groups -d '{"name": "payments"}'
curl -u <admin-user>:<admin-password> -X POST http://localhost:8080/api/groups/<group id>/members \
  -d '{"type": "idp_group", "id": "/payments-oncall"}'
```

Der `type` eines Mitglieds ist `user`, `group` oder `idp_group`. Gruppen gehören nicht zu einem
Konfigurationsbündel.

## Jemanden die Webhooks verwenden lassen {#let-someone-use-the-webhooks}

Bearbeiter und Administratoren dürfen beide Webhooks verwenden. Alle anderen brauchen eine
Webhook-Stufe, die Sie auf **/admin/access** je Benutzer, Gruppe, Anbietergruppe oder Rolle setzen.
Wählen Sie den Empfänger aus der Liste. Wer sich noch nicht angemeldet hat, kommt unter **Nicht
aufgeführte Person**:

| Stufe | API-Wert | Webhooks |
| --- | --- | --- |
| keine | `none` | Keine |
| Alertmanager | `alertmanager` | `/webhook/alertmanager` |
| Universal | `universal` | `/webhook/universal` |
| beide Webhooks | `all` | Beide |
| beide, und Token verwalten | `admin` | Beide, dazu die Verwaltung der Token aller |

```bash
curl -u <admin-user>:<admin-password> -X PUT http://localhost:8080/api/access/webhooks \
  -d '{"principal_type": "group", "principal_id": "<group id>", "level": "alertmanager"}'
```

`principal_type` ist `user`, `group`, `idp_group` oder `role`. Mit einer Stufe können sie eigene
Token ausstellen. Siehe [Webhook-Absender authentifizieren](../webhook-tokens/). Um die Stufe zu
entziehen, verwenden Sie **Entziehen** in ihrer Zeile oder die Stufe `none`. Teamster widerruft
diese Token dann bei ihrer nächsten Verwendung. Eine `group` nennen Sie mit der ID von ihrer
Gruppenseite, nicht mit ihrem Namen. Teamster lehnt eine Gruppe ab, die es nicht gibt, außer bei
`none`, damit Sie eine veraltete Zeile weiter entfernen können.

## Jemanden Personen anschreiben lassen {#let-someone-message-people}

Eine Nachricht, die Personen nennt, braucht ein Token, das sie nennen darf. Siehe [Ein Token
Personen nennen lassen](../webhook-tokens/#let-a-token-name-people). Jede angemeldete Person darf
sich selbst nennen. Andere zu nennen erfordert die Stufe **beliebige**. Setzen Sie sie auf
**/admin/access** unter **Wer Personen anschreiben darf** und wählen Sie den Benutzer, die Gruppe,
Anbietergruppe oder Rolle aus der Liste. Administratoren haben sie bereits. Erteilen Sie sie den
Personen, die Hinweise an Kollegen versenden, etwa Office-Administratoren. Die Stufe **beliebige,
und Rundsendung an alle** erlaubt zusätzlich, eine Nachricht an alle zu senden, die der Bot
erreichen kann. Siehe [Eine Nachricht an alle senden](../broadcasts/).

| Stufe | API-Wert | Sie und ihre Token dürfen nennen |
| --- | --- | --- |
| nur sich selbst | `none` | Nur sich selbst |
| beliebige | `anyone` | Jede Person im Mandanten |
| beliebige, und Rundsendung an alle | `everyone` | Jede Person, und [alle auf einmal](../broadcasts/) |

```bash
curl -u <admin-user>:<admin-password> -X PUT http://localhost:8080/api/access/messages \
  -d '{"principal_type": "idp_group", "principal_id": "<provider group>", "level": "anyone"}'
```

`principal_type` ist `user`, `group`, `idp_group` oder `role`. `none` nimmt die Stufe zurück, ebenso
**Entziehen** in ihrer Zeile. Ihre Token mit **beliebige** oder **beliebige, und Rundsendung**
nennen dann ab der nächsten Anfrage nur noch ihren Ersteller. In Cedar ist **beliebige** die Aktion
`message` auf `People::"*"` und **beliebige, und Rundsendung an alle** die Aktion `broadcast`. Jede
schließt die Stufen darunter ein, bis hinab zu `messageSelf`, der Aktion, die jeder hat. Siehe [ADR
0082](https://github.com/pflege-de-labs/teamster/blob/main/docs/adr/0082-naming-people-takes-permission.md)
und [ADR
0083](https://github.com/pflege-de-labs/teamster/blob/main/docs/adr/0083-broadcasts-run-in-the-background.md).

## Einen Datensatz teilen {#share-a-record}

Wer eine Vorlage, ein Ziel, eine Route, einen Webhook-Endpunkt oder eine Gruppe anlegt, ist ihr
Eigentümer. Um einen Datensatz zu teilen, öffnen Sie ihn. Sein Feld heißt **Wer diese Vorlage
verwalten darf** (oder dieses Ziel, diese Route, diesen Webhook, diese Gruppe). Zugriff geben Sie
unter **Jemandem Zugriff geben**, das zunächst eingeklappt ist:

1. Wählen Sie unter **Geben an** einen Benutzer, eine Gruppe, eine Anbietergruppe oder eine Rolle
   aus der Liste. Jeder Eintrag trägt ein Kennzeichen für seine Art, und durch Tippen suchen Sie
   nach Name, E-Mail oder ID. Das gilt für jede Auswahl. Bei mehr als 200 Benutzern zeigt die Liste
   die ersten 200. Die Eingabe von mindestens zwei Zeichen durchsucht alle Benutzer und fügt die
   Treffer hinzu. Suchen dürfen Admins, Editoren und alle, für die ein Datensatz freigegeben wurde.
   Wer sich noch nicht angemeldet hat, steht nicht darin. Öffnen Sie **Nicht aufgeführte Person**,
   wählen Sie die Art und geben Sie stattdessen das Subject, den Namen der Anbietergruppe oder der
   Rolle ein.
2. Haken Sie an, was er **Darf**, und klicken Sie auf **Speichern**.

Eine Gruppe muss existieren. Teamster nimmt einen Benutzer oder eine Anbietergruppe an, die sich
noch nicht angemeldet hat. Der Hinweis sagt, dass der Zugriff gilt, sobald sich der Benutzer oder
jemand aus der Anbietergruppe anmeldet.

| Aktion | Im Formular | Erlaubt |
| --- | --- | --- |
| `read` | lesen | Den Datensatz sehen |
| `update` | ändern | Ihn ändern |
| `delete` | löschen | Ihn löschen |
| `attach` | in Routen und Webhooks verwenden | Routen und Webhooks auf ihn zeigen lassen |
| `share` | teilen | Anderen geben, was man selbst hat |
| `own` | besitzen (alles, auch Eigentum weitergeben) | Alles, auch das Eigentum weitergeben |

Wer schon etwas hat, steht in einer Zeile, hinter dem Namen fünf Stellen: `r w d a s` für lesen,
ändern, löschen, in Routen und Webhooks verwenden und teilen. Ein `-` steht für eine Stelle, die er
nicht hat. Wem der Datensatz gehört, der zeigt stattdessen **Eigentümer**. Die Legende unter dem
Feld schreibt die Buchstaben aus. **bearbeiten** an einer Zeile öffnet ihre Kästchen. Ändern Sie die
Häkchen und klicken Sie auf **Speichern**, um zu ersetzen, was er hat. Ohne Häkchen entzieht
Teamster ihm alles. **Entziehen** entfernt die Zeile.

Niemand kann mehr vergeben, als er selbst hat. Wer keine Rolle, aber einen geteilten Datensatz hat,
landet auf **Konfiguration → Vorlagen** und sieht nur das, was geteilt wurde.

`create` auf eine ganze Sammlung wird über die API erteilt:

```bash
curl -u <admin-user>:<admin-password> -X POST http://localhost:8080/api/sharing \
  -d '{"principal_type": "group", "principal_id": "<group id>",
       "resource_type": "Route", "resource_id": "*", "actions": ["create"]}'
```

`GET /api/sharing?type=Template&id=<id>` listet die Berechtigungen eines Datensatzes,
`DELETE /api/sharing/<id>` widerruft eine.

## Mehrere Datensätze auf einmal teilen {#share-several-records-at-once}

{{% steps %}}

### Art der Ressource wählen {#pick-a-kind-of-resource}

Öffnen Sie die **Zugriffsübersicht** (**/admin/access**), wählen Sie eine **Art der Ressource**
(Vorlagen, Ziele, Routen, Webhook-Endpunkte oder Gruppen) und klicken Sie auf **Anzeigen**.
Aufgeführt sind nur Datensätze, die Sie teilen (`share`) dürfen. Gibt es keine, sagt die Seite, dass
Sie noch nichts freigeben dürfen.

### Datensätze anhaken {#tick-the-records}

Haken Sie sie unter **Einträge** an. **Wer hat Zugriff** neben einem Datensatz öffnet unter dem
Formular sein Feld **Wer diese … verwalten darf**, in dem Sie einzelne Berechtigungen ändern oder
entziehen. **Bearbeiten** öffnet den Datensatz.

### Wer und was festlegen {#choose-who-and-what}

Wählen Sie den Empfänger unter **Geben an** oder unter **Nicht aufgeführte Person**, haken Sie an,
was er **Darf**, und klicken Sie auf **Für Auswahl erteilen**.

{{% /steps %}}

Speichern ersetzt, was dieser Empfänger auf jedem angehakten Datensatz hat, ganz oder gar nicht.
Dürfen Sie es auf einem Datensatz nicht vergeben, speichert Teamster nichts, und der Fehler nennt
diesen Datensatz so, wie die Liste ihn zeigt. Wie bei einem einzelnen Datensatz muss eine Gruppe
existieren. Teamster nimmt einen Benutzer oder eine Anbietergruppe, die sich noch nicht angemeldet
hat, mit einem Hinweis an. `own` wird hier nicht angeboten. Eigentum geben Sie an einem einzelnen
Datensatz weiter.

## Einen Benutzer deaktivieren {#disable-a-user}

**/admin/users** (Administratoren) listet alle, die sich angemeldet haben, mit den Rollen und
Gruppen ihrer letzten Anmeldung. **Deaktivieren** beendet die Sitzungen des Benutzers sofort,
verweigert seine nächste Anmeldung und legt seine Webhook-Token still. **Aktivieren** macht das
rückgängig. Niemand kann sich selbst deaktivieren, und die lokale Anmeldung lässt sich nicht
deaktivieren.

```bash
curl -u <admin-user>:<admin-password> -X POST http://localhost:8080/api/users/disabled \
  -d '{"subject": "<subject>"}'
```

`DELETE` auf denselben Pfad aktiviert den Benutzer wieder. `GET /api/users?q=<text>` durchsucht die
Liste.

## Eine Rolle auf bestimmte Teams und Kanäle beschränken {#limit-a-role-to-some-teams-and-channels}

{{% steps %}}

### Kanalbereiche öffnen {#open-permissions}

Öffnen Sie als Administrator **Zugriff → Kanalbereiche** (**/admin/permissions**) und wählen Sie
eine Rolle.

### Ankreuzen, was sie erreichen darf {#tick-what-it-may-reach}

Kreuzen Sie im Baum Teams und Kanäle an. Ein angekreuztes Team berechtigt alle seine Kanäle, auch
später hinzugefügte. Einzeln angekreuzte Kanäle berechtigen nur diese.

### Speichern {#save}

Speichern ersetzt in einer Transaktion, was die Rolle bisher hatte.

{{% /steps %}}

{{< callout type="info" >}}
Eine Rolle ohne Berechtigung erreicht alles. Die Einschränkung beginnt mit ihrer ersten
Berechtigung. Administratoren werden nie eingeschränkt.
{{< /callout >}}

Berechtigungen bestimmen, was eine Sitzung **sehen** darf, und ebenso, wohin sie zustellen darf. Die
Auswahllisten für Team und Kanal bieten nur Berechtigtes an. Ein Ziel außerhalb der Berechtigungen
fehlt in den Listen und in der API, es sei denn, eine Berechtigung an diesem Ziel nennt die Person.
Diese Berechtigung zeigt den einen Datensatz und erlaubt die Aktionen, die sie enthält.
[Rollen und Eigentum](../../concepts/ownership/) listet sie auf. Jeden anderen Schreibzugriff und
jede Route, die über die Berechtigungen hinaus zeigt, lehnt Teamster mit `403` ab.

Skripte verwenden `PUT /api/grants/role`, das die Berechtigungen einer Rolle wie die Seite ersetzt:

```bash
curl -u <admin-user>:<admin-password> -X PUT http://localhost:8080/api/grants/role \
  -d '{"role": "editor", "scopes": [{"team_id": "<team id>"},
       {"team_id": "<team id>", "channel_id": "<channel id>"}]}'
```

Eine leere `channel_id` steht für das ganze Team. `/api/grants` fügt einzelne Berechtigungen hinzu
und listet sie.
