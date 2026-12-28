# Roborock setup UX Implementation Plan
Goal: guided configuration, no visible JSON in final package. Architecture: native panel.action select prompts, private atomic preferences migration, fail-closed scope.
- Write failing legacy migration, restart, invalid scope and wizard option tests.
- Implement preferences migration and validated room/device editing, without cleaning commands.
- Preserve switch and country; translate labels; add safe icon. Package bridge with legacy settings, then final manifest without legacy settings.
- Test all, vet, inspect archives, install bridge and verify retained configuration, then final and verify account and room wizard. Resume physical test only after successful deployment and map recovery.
