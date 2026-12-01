# Categories API

Base path: `/api/v1/categories`

All successful responses except DELETE use `{ "data": ... }`. Errors use `{ "error": { "code": "...", "message": "..." }, "request_id": "..." }`.

## Endpoints

- `GET /api/v1/categories` — list categories.
- `POST /api/v1/categories` — create a category.
- `GET /api/v1/categories/{id}` — retrieve one category.
- `PATCH /api/v1/categories/{id}` — update supplied fields.
- `DELETE /api/v1/categories/{id}` — delete an empty category with no children.

List query parameters:

- `page` (default `1`), `per_page` (default `20`, maximum `100`).
- `search` searches category name and slug.
- `parent_id=<uuid>` filters children of a parent; `parent_id=root` filters top-level categories.
- `is_active=true|false` filters by active state.
- `sort=name|created_at|updated_at|sort_order` and `order=asc|desc`.
  s
  Create example:

```json
{
    "name": "Столы",
    "slug": "stoly",
    "description": "Изделия категории",
    "is_active": true,
    "sort_order": 10
}
```

Update example:

```json
{
    "is_active": false,
    "description": null
}
```

A category cannot be deleted while it has products or child categories. A category cannot be deactivated while it is the primary category of a published product. A child category cannot be moved beneath another child category. A child category containing products cannot be promoted to a top-level category; product redistribution must be performed explicitly before that structural change.
