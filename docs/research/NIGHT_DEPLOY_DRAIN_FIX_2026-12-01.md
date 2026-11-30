# SIVA migration drain

`DRAIN_API_FOR_MIGRATIONS=1` opts into a Compose deploy that stops the SIVA API and its in-container workers before running `/app/migrate` from the incoming image. Image build and transfer, Compose validation, and the Postgres health check happen before the stop. A successful migration permits the normal Compose start and health checks. The flag requires both backend deployment and migrations. Direct VPS applies also require the incoming `API_TAG`.

Use the drain for the Platonus certificate checkpoint migration (`013`) and the WhatsApp certificate delivery binding migration (`016`). Older API recovery only recognizes the earlier checkpoint states, and its PDF worker assumes the earlier pending-row key and outbox protocol. For feed delivery migration `015`, pause the separate SIVA feed collector and confirm its running container has exited before deploying. [VPS procedure](../deployment/vps.md#compose-миграциясы-кезінде-api-ді-тоқтату)

## Release

For a release with a WhatsApp transport change, the existing WABOT-only deploy can go first. Run the following commands from the same clean release revision after taking a verified backup and holding other SIVA deployments. The second invocation uses explicit flags because a successful WABOT-only deployment records the release SHA even while API and web remain on their earlier tags.

```bash
DEPLOY_WABOT=true DEPLOY_BACKEND=false DEPLOY_FRONTEND=false RUN_MIGRATIONS=false \
  bash docker/smart-deploy.sh

DRAIN_API_FOR_MIGRATIONS=1 DEPLOY_BACKEND=true DEPLOY_FRONTEND=true RUN_MIGRATIONS=true \
  DEPLOY_WABOT=false DEPLOY_TIMERS=false bash docker/smart-deploy.sh
```

Both commands use the existing WhatsApp session volume. Check the transport after its restart, then check migration output, the new API health, and public health after the second step. Apply changes to other services and timers explicitly if the release includes them. Stopping the API can interrupt active requests and WebSockets, including requests from the transport. An already-dispatched Platonus write can still finish upstream, and a PDF already handed to the transport can still be delivered.

## Recovery

If stopping the API fails, investigate the Compose service before retrying. If the migration fails, the API stays stopped. Earlier SQL files can already be committed, and the Compose env file can already name the incoming image. Compare the migration output with `schema_migrations`, then apply a corrected, schema-compatible release with the drain enabled. Keep the feed collector paused during recovery when migration `015` is in scope. The drain failure leaves `DEPLOYED_SHA` at its previous value, which can be the SHA from a preceding WABOT-only apply.

Rolling back an API image after migration requires compatibility with the actual schema and outstanding certificate state. In particular, the pre-`013` writer is unsafe with unresolved new checkpoints. A rollback across `016` requires a coordinated database restore or a verified schema and data recovery plan. Consider changes made since the backup and external certificate or message deliveries before restoring. [Database recovery](../operations/backup-restore.md)

## Verification

Local shell syntax and whitespace checks passed. Stub Docker, SSH, systemd, and health checks exercised laptop-to-VPS flag propagation, image shipping before the stop, Postgres readiness, API stop → migrate → restart ordering, whole-stack apply ordering, missing images, failed stop, failed migration, preserved normal deployment and migration exit status, invalid flag combinations at both entry points, and the two-stage WABOT then API/web deployment. The fake migration checked the recorded API state upon entry. Production remained untouched.
