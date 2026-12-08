# Post-upstream integration: trading isolation

After v0.14.1 merge, tabs may duplicate strategy IDs and symbols/intervals.
Those fields alone are not sufficient to transfer an armed trading session.
Changing active tab/cell explicitly disarms the strategy bridge, drops its
unsent queue and resets the independent signal webhook baseline. Replay
cannot arm or poll automatic trading or emit a strategy webhook. These
guards do not cancel submitted orders or the separate protection guardian.

Configuration bundles retain the upstream one-chart-area import policy.
Order confirmation bypass settings, live strategy sizing/configuration
and notifications are local-machine policy, omitted (zeroed) on export
and preserved on import. An import may replace scripts/chart indicator IDs;
it disarms, clears the selected strategy ID, disables the signal hook until
explicit user action and resets the cursor. Local webhook endpoints remain
local. No live orders or network webhooks are required for these tests.

Chan sequence, direction selection and replay state are cell-local; existing
live forecast/plan files remain shared by their existing dataset keys. This
is a source review, not a proof of every multi-tab interaction.
