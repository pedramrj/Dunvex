# Sales and payments (v1.13)

Dunvex can sell subscriptions on its own: a web shop, a **Renew** button on every user page, the Telegram bot,
and wallets for resellers. Everything is under **Sales** in the panel. Payment details are set by the owner only.

## Plans

A plan is what a buyer gets: data, days, devices at once, optionally only some protocols, and whether the time
starts at the first connection. A hidden plan is not offered in the shop or the bot, and resellers cannot use it.

Data, days and devices each need a number, in the digits of any keyboard: 0 is no limit, and beside each field stands
what will be sold. Up to v1.46.0, data typed in Persian or Arabic digits, or left empty, was saved as no limit. Look at
**Sales › Plans** for plans that say "Unlimited" and should not. A plan you correct counts for the orders made after it;
the orders and users from before keep what they got.

When a plan is applied to an existing user (a renewal):

- an active user keeps the data left, the usage is set back to zero and the days are added to the time left;
- a user who has not connected yet gets the data and the days added to what was already bought;
- an expired or used-up user starts over with the plan;
- a disabled user is enabled again.

## Payment methods

| Method | How it is confirmed |
|---|---|
| Card to card | The buyer sends a photo of the receipt (JPEG, PNG or WebP, up to 5 MB) or a tracking number; an admin approves it in the panel or with one tap in the bot. |
| ZarinPal | Online payment; the panel verifies it with ZarinPal before the order is paid. Prices are in Toman (ZarinPal is sent Rial). Test mode uses `sandbox.zarinpal.com`, where no money moves. |
| USDT (TRC20) | Each order gets its own amount (the price over your rate, rounded up to the cent, plus a few thousandths). The panel checks your address on TronGrid every 30 seconds and pays the order when exactly that amount arrives. |
| USDT on TON | The same, on the TON chain: the panel reads the transfers to your TON address on toncenter's public index every 30 seconds, with no account and no key. Only Tether's own USDT counts: a transfer is taken only when it comes from a jetton wallet that the USDT master itself names, so a token that merely calls itself USDT pays nothing. It uses the price of 1 USDT set for TRON. |
| Toncoin (TON) | The same, in TON, at the price of 1 TON you set in the shop's own currency. That price does not follow the market: keep it current. |

Use a TRON address that is yours alone (a personal wallet, not an exchange address shared by many people):
a matching amount sent by someone else to a shared address would pay the order. A TronGrid key is optional
and only raises the rate limit. The same goes for the TON address (it starts with UQ or EQ; a testnet address is
refused). On the order page and in the bot, a TON order's QR code is a `ton://transfer/…` link: a TON wallet such
as Tonkeeper that scans it fills in the address, the exact amount and the order's code as the comment.

Each order is paid exactly once, even when two admins approve it at the same time. Unpaid orders expire after
the hours you set (USDT after two hours); an order waiting for approval never expires. A rejected receipt can be
sent again from the same order page.

## Currencies

The shop keeps its books in one currency, its **own currency** (Sales › Payments): plan prices, reseller wallets
and the sales totals are in it.

- A panel that sold before currencies existed keeps Toman, and its prices mean exactly what they meant (also when
  its SQLite file is imported). A new panel starts in the currency of its owner's language: Toman for Persian,
  yuan for Chinese, rouble for Russian, lira for Turkish, rupee for Urdu, else the dollar. Once prices are saved,
  that currency is written down and does not change by itself.
- **Currencies buyers pay in:** Toman (IRT), Rial (IRR), USD, USDT, RUB, CNY, TRY, AED and PKR, plus any you add
  (a code of 3 to 5 capital letters, the sign shown after the amount, and 0 to 6 decimals). Each plan has a price
  in each of them; a plan with no price in a currency is not sold in it. When there is more than one, the shop
  shows a switch between them above its plans.
- Amounts are whole numbers of each currency's smallest unit (a Toman, a cent) and are never added across
  currencies: totals are shown per currency.
- Every reader sees amounts the way their language writes them: «۱۵۰٬۰۰۰ تومان», "150,000 Toman", "$5.50",
  "5,50 ₽".
- Which method takes which currency: a card takes the currency it is marked with (a card with none takes the
  shop's own); ZarinPal takes Toman and Rial; USDT (on TRON or TON) takes dollars and USDT one for one, and the
  shop's own currency at your price of 1 USDT; Toncoin takes the shop's own currency at your price of 1 TON.
- The sales export (CSV) writes plain amounts (no grouping, a dot before the decimals: `150000`, `5.50`) with
  the currency's code in its own column, so a spreadsheet in any language reads them as numbers.

## Other ways to get paid (not built in)

Each of these needs a merchant account with a company (a registered business, identity checks) and an API key
from it, which Dunvex cannot open for you, and several do not serve the countries Dunvex is made for. They are
listed so it is clear they are left out on purpose, not forgotten.

| Method | Where it is used | What it needs |
|---|---|---|
| Stripe | Most of the world, outside the sanctioned countries | A business account with identity checks |
| YooKassa / YooMoney | Russia | A Russian company or sole trader, and a contract |
| Alipay / WeChat Pay | China | A Chinese business licence, or a cross-border acquirer |
| iyzico / Papara | Turkey | A Turkish company and identity checks |
| JazzCash / Easypaisa | Pakistan | A merchant account with a Pakistani business |
| Payeer | Russia and its neighbours | A merchant account and an API key |
| NOWPayments and other crypto gateways | Worldwide | An account and an API key; the built-in USDT and Toncoin need neither |

Card to card with your own cards, in any currency, works everywhere without any of them.

## Where people buy

- **Web shop**: `https://<your address>/<subscription path>/shop/`. The link is shown under Sales.
- **Renew button**: when the shop is on and has plans, every user's subscription page shows a Renew button that
  opens the shop for that user.
- **Telegram bot**: anyone who opens the bot sees the plans; buyers pick a method, send the receipt photo in the chat,
  and get their subscription link and QR when it is approved. Admins get the receipt with Approve and Reject buttons.

A purchase without an existing user creates one, named after the contact the buyer gave.

## Reseller wallets

When wallets are on, resellers top up their balance (with any method the owner turned on) and every user they
create or renew from a plan is paid from it, at the plan price minus the reseller discount. A reseller must choose
a plan when wallets are on. If a user cannot be created after paying, the money goes back to the wallet. The owner
can see every wallet, its history, and add or take away balance by hand.

## API

| Method | Path | Role | What it does |
|---|---|---|---|
| GET | `/billing` | A | Settings (keys hidden from admins), shop link and sales numbers |
| GET | `/billing/orders/export` | R | The orders the filters select, as a CSV file (plain amounts, the currency in its own column) |
| PUT | `/billing/settings` | O | Change the shop and payment settings |
| GET | `/billing/plans` | R | Plans (resellers see the ones for sale, with their price) |
| POST / PUT / DELETE | `/billing/plans[/{id}]` | A | Add, change or remove a plan |
| GET | `/billing/orders?status=review` | R | Orders (`review`, `open`, `paid`, …; resellers see their own) |
| POST | `/billing/orders/{id}/approve` · `reject` · `cancel` | A | Act on an order |
| GET | `/billing/orders/{id}/receipt` | A | The receipt image |
| POST | `/users/{id}/renew` | R | Renew a user with `{"planId": 1}` (a reseller's wallet pays) |
| GET | `/wallet` · POST `/wallet/topup` | R | Your balance and history; start a top-up with `{"amount": 500000, "method": "card"}` |
| GET / POST | `/billing/wallets/{id}` | O | A reseller's history; change it with `{"amount": -10000, "note": "…"}` |

`POST /users` also takes `"planId"` to create users from a plan.
