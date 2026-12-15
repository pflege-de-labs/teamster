---
title: Rollen und Eigentum
weight: 3
---

Teamster entscheidet in zwei Ebenen, wer was darf. Eine **Rolle** kommt aus Ihrem Identitätsanbieter
und gilt für die gesamte Konfiguration. **Berechtigungen an einzelnen Datensätzen** vergeben die
Eigentümer. Beide werden als [Cedar](https://www.cedarpolicy.com/)-Richtlinien ausgewertet, die in
das Binary eingebaut sind. Wie Sie Rollen zuweisen, Datensätze teilen und Gruppen verwalten,
beschreibt [Rollen und Zugriff verwalten](../../guides/roles/).

## Rollen {#roles}

Drei Rollen sind eingebaut; jede schließt die darunterliegende ein:

| Rolle | Darf |
| --- | --- |
| `admin` (**Administrator**) | alles, auch alles, was spätere Releases hinzufügen |
| `editor` (**Bearbeiter**) | die Konfiguration lesen und ändern |
| `viewer` (**Betrachter**) | sie lesen und den eigenen Chat verknüpfen oder die Verknüpfung aufheben |

**Rollen werden eins zu eins über den Namen zugeordnet.** Eine Rolle `editor` beim Anbieter ist die
Teamster-Rolle `editor`. Eine Rolle mit einem anderen Namen, etwa `auditor`, kommt unter ihrem
eigenen Namen an. Sie gewährt nichts, solange keine Richtlinie sie nennt. Deshalb ist es sicher,
alle Rollen durchzureichen.

**Die Rolle wird bei der Anmeldung festgelegt** und reist mit der Sitzung. Eine Änderung beim
Anbieter gilt ab der nächsten Anmeldung der Person. Wer in seinem Claim keine der drei Rollen trägt,
erhält `auth.default-role`. Bleibt der Wert leer, meldet sich die Person ohne Zugriff an.

**Die lokale Anmeldung ist immer Administrator.** Sie ist der Weg zurück, wenn der
Identitätsanbieter ausgefallen oder sein Claim falsch ist.

### Eine Rolle auf Teams und Kanäle einschränken {#narrowing-a-role-to-teams-and-channels}

Ein Administrator kann einschränken, wohin eine Rolle zustellen darf, indem er ihr bestimmte Teams
oder Kanäle freigibt. Eine Rolle ohne Freigabe erreicht jedes Team und jeden Kanal. Sobald eine
Freigabe eine Rolle nennt, erreicht sie nur noch das, was ihre Freigaben nennen. Freigaben
begrenzen auch, was die Rolle sieht: Auswahllisten und Übersichten zeigen nur freigegebene Teams
und Kanäle. Ein Datensatz, der mit der Person geteilt ist, bildet die Ausnahme, siehe
[Teilen ergänzt Rollen](#owning-and-sharing-records). Administratoren werden nie eingeschränkt.

## Datensätze besitzen und teilen {#owning-and-sharing-records}

Wer eine Vorlage, ein Ziel, eine Route, einen Webhook-Endpunkt oder eine Gruppe anlegt, **besitzt**
sie. Der Eigentümer oder jeder, der `share` daran hält, kann einem Benutzer, einer Gruppe, einer
Anbietergruppe oder einer Rolle Aktionen an genau diesem Datensatz geben:

| Aktion | Erlaubt |
| --- | --- |
| `read` | den Datensatz sehen |
| `update` | ihn ändern |
| `delete` | ihn löschen |
| `attach` | Routen und Webhooks darauf verweisen lassen, etwa an ein Ziel routen oder mit einer Vorlage rendern |
| `share` | anderen geben, was man selbst hält |
| `own` | alles, auch das Eigentum weitergeben |

Niemand kann mehr vergeben, als er selbst hält. Wer `own` vergibt oder entzieht, wird dadurch
ebenfalls Eigentümer.

Um einem Empfänger dieselben Aktionen auf mehreren Datensätzen einer Art auf einmal zu geben,
nutzen Sie die **Zugriffsübersicht** (`/admin/access`); siehe
[Mehrere Datensätze auf einmal teilen](../../guides/roles/#share-several-records-at-once). **Mein
Zugriff** (`/admin/me`) listet, was mit Ihnen geteilt wurde, und über wen.

Teilen ergänzt Rollen, es ersetzt sie nicht. Bearbeiter dürfen weiterhin alles bearbeiten. Wer
keine Rolle hat, aber einen geteilten Datensatz, landet auf **Konfiguration → Vorlagen** und sieht
nur das Geteilte. Seiten, die aus der gesamten Konfiguration entstehen, bleiben für diese Person
geschlossen: das Routing-Bild, Vorschauen und der Export.

Die Einschränkung einer Rolle auf Teams und Kanäle verbirgt keinen Datensatz, der mit der Person
geteilt ist. Eine Freigabe am Datensatz selbst öffnet genau dieses eine Ziel oder diesen einen
Webhook-Endpunkt außerhalb der Einschränkung. Sie kann den Benutzer, eine Gruppe, eine
Anbietergruppe oder die Rolle nennen. Eine Freigabe an der ganzen Sammlung zählt nicht. Die Person
erhält nur die Aktionen, die diese Freigabe enthält. Die eigenen Aktionen der Rolle zählen dort
nicht:

* `read` zeigt den Datensatz in den Übersichten, auf seiner Seite und in der API.
* `update` lässt sie ein Ziel ändern, aber nicht in einen anderen Kanal verschieben. Das
  Verschieben braucht den Kanalbereich der Rolle.
* `delete` lässt sie ein Ziel löschen. Die Datensatzseite zeigt **Bearbeiten** und **Löschen**
  nur, wenn sie diese nutzen können.
* `attach` bleibt durch den Kanalbereich der Rolle eingeschränkt. Sie können das Ziel öffnen,
  aber nicht dorthin routen.
* Eine Freigabe an einem Ziel zeigt die Webhook-Endpunkte dahin nicht. Jeder Schreibzugriff auf
  einen Webhook-Endpunkt bleibt durch den Kanalbereich der Rolle eingeschränkt.

## Gruppen {#groups}

Eine Gruppe fasst Benutzer, andere Gruppen und die Gruppen zusammen, die Ihr Identitätsanbieter in
`auth.groups-claim` sendet. Berechtigungen an einem Datensatz vergeben Sie an eine Gruppe genauso
wie an einen Benutzer, sodass der Zugriff der Mitgliedschaft folgt. Gruppen lassen sich
verschachteln, aber eine Gruppe kann nie sich selbst enthalten.

Gruppen gehören zu einer Installation: Ein Konfigurationspaket nimmt sie nicht mit.

## Zugriff auf Webhooks {#webhook-access}

An einen Webhook zu senden ist eine eigene Berechtigung. Bearbeiter und Administratoren dürfen beide
Webhooks verwenden. Alle anderen brauchen eine Webhook-Stufe, die ihnen, ihrer Gruppe oder ihrer
Rolle gewährt wurde: **keine**, **Alertmanager**, **Universal**, **beide Webhooks** oder **beide,
und Token verwalten**. Letztere Stufe verwaltet zusätzlich die Token aller.

Ein Webhook-Token sendet nur dorthin, wohin sein Ersteller senden darf, und das wird bei jeder
Anfrage erneut geprüft. Wird der Ersteller deaktiviert oder verliert er seine Stufe, sind seine
Token sofort widerrufen. Siehe
[Einen Webhook-Absender authentifizieren](../../guides/webhook-tokens/).

Personen in einer Nachricht zu nennen ist ebenfalls eine Berechtigung. Jeder darf sich selbst
nennen. Andere zu nennen erfordert eine Freigabe, die Administratoren haben. Ein Token nennt
Personen nur, soweit seine eigene Nachrichtenstufe und die Berechtigung seines Erstellers es beide
erlauben. Siehe [Jemanden Personen anschreiben
lassen](../../guides/roles/#let-someone-message-people).

## Jede Änderung wird aufgezeichnet {#every-change-is-recorded}

Teamster schreibt Änderungen an Berechtigungen, Gruppenmitgliedschaften und deaktivierten Benutzern
in das Änderungsprotokoll. Es zeichnet eine Änderung einer Gruppenmitgliedschaft in derselben
Transaktion auf: Lässt sich der Eintrag nicht schreiben, findet die Änderung nicht statt. Siehe [Ein
Änderungsprotokoll führen](../../guides/audit-trail/).
