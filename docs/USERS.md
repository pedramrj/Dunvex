# Tags and filters

Tags are your own labels on users: `vip`, `family`, `office`, a city, the shop they came from. They help you find
users, act on many at once and send a message to one group. Users carry no tags until you add them, except the free
trials of the Telegram bot, which get the tag `trial`.

## Adding tags

- **One user**: open the user, press **Edit**, and type in **Tags**. Enter or a comma (`,` or `،`) adds the tag;
  Backspace in an empty field removes the last one. The tags already in use are offered under the field.
- **New users**: the same field is in **New user**; when you create many users at once, they all get the tags.
- **Many users**: select them on the **Users** page and press **Tag**. Choose **Add** or **Remove**, type the tag or
  pick one in use, and confirm. Users who already have it (or no longer have it) are left as they are.

A tag is up to 24 characters; spaces inside it are kept, and a user carries at most 12 tags. Case does not matter:
`VIP` and `vip` are one tag, written the way it was first used.

Tags are labels only: adding or removing one changes nothing for the user's connections, and no core is reloaded.
The one exception is a tag given a country (**Settings › Countries › A country per tag**): its users are counted in
that country unless the user has a country of their own, which decides the order of their configs, the sites that
open directly on their devices and their emergency configs ([COUNTRIES.md](COUNTRIES.md)).

## The user's country

When the panel serves more than one country, a user's flag shows the country they are counted in, and hovering it
says why: set on the user, by a tag, detected from where the subscription was fetched, last seen there, or the
default. **Edit › User's country** sets it by hand; *Automatic* leaves it to the panel. The user's details show it
too. See [COUNTRIES.md](COUNTRIES.md#a-users-country-a-relays-country).

## New keys

When a user's link has come into other hands, open the user and press **New keys**. They get a new subscription link and
new keys for every protocol, WireGuard and AmneziaWG too, and all they had before ends: the link, the links of the panel
they came from, and every config. Send them the new link. An app that is connected at that moment may stay connected
until it connects again, and on a server with a WireGuard inbound Xray starts again for the change.

The Telegram proxy (MTProto), and a DNS tunnel whose **Sign-in** is *Open, no password*, have one link for everybody,
which **New keys** does not change. To cut somebody off there, delete the Telegram proxy and add it again, or set the
tunnel's sign-in to each user's name and password; everybody needs the new link then.

A Telegram chat that was linked with the old link stays linked, and the page of an old order goes on showing the user's
link, the new one too. If somebody else had the old link, send the new one another way.

Up to v1.46.0, **New keys** left the WireGuard key and the links of the old panel as they were: press it again for
everybody it was meant for.

It ends the old links that this server knows of. One that v1.45 closed is forgotten here, and so is one whose backup has
not been given yet: the backup brings it back, and it opens the user. Give the backup first, then press **New keys**.

## Filters

Under the status tabs on the **Users** page:

| Filter | Users |
| --- | --- |
| Running out | still running, with 7 days or less, or 20% of their data or less, left |
| Never connected | users who have not connected once |
| Unlimited data | users with no data limit |
| A tag | users with that tag; pick several and a user must carry all of them |
| Owner | owner and admins: the panel's own users, or one reseller's |

Filters add up with the status tab and the search (which also looks in tags). The bar shows how many users match and
**Clear filters** puts it back. A tag under a user's name is a shortcut: press it to filter by it. On a phone the
filters fold behind the **Filters** button.

**Select all** then picks only the users shown, so a filter followed by a bulk action works on exactly that group:
extend the users running out, reset those never connected, or message one tag.

## Messages to a tag

In **Broadcast**, **By tag** sends the message to the users with one tag. Each tag shows how many of its users have
linked Telegram (they get the message). See [BROADCAST.md](BROADCAST.md).

## Resellers

A reseller sees, filters and tags only their own users, and the tag list shows only the tags on their users.

## API

| Method | Path | Role | |
| --- | --- | --- | --- |
| GET | `/users?tag=vip&tag=iran` | R | Users with every tag asked for (case does not matter) |
| GET | `/users/tags` | R | The tags in use and how many users carry each, the most used first: `[{"tag":"vip","count":12}]` |
| POST / PUT | `/users`, `/users/{id}` | R | `"tags": ["vip", "family"]` sets a user's tags (the list replaces the old one) |
| POST | `/users/bulk` | R | `{"ids":[1,2],"action":"tag","tag":"vip"}` adds a tag; `"untag"` removes it. Answers `{"affected": N}` |
