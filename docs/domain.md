# Domain notes

## Business flow

1. **Catalog** — staff maintain products and categories.
2. **Farm** — plots, crop batches, activities, harvest events add stock.
3. **Sell** — orders deduct stock; payments reduce công nợ.
4. **Reports** — revenue, top products, yield vs sold, receivables, profit.

## Default credentials

Created by `make seed` (not on every API start):

- Username: `owner`
- Password: `owner123`

Change immediately in production. (`OWNER_USERNAME` / `OWNER_PASSWORD` in `.env` replace these.)

Demo accounts for API testing come from `make seed-demo`, see the [README](../README.md).

## Money

All amounts are integer VND (đồng).
