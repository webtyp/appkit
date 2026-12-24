# Tests

| Test | Rule |
|---|---|
| [TestBrowserBuild_AppkitImportsNoServerCode](../tests/browser_build_test.go) | la raíz de `appkit` y `appkit/browser` no importan código de servidor |
| [TestCallQueueAdapter_AllMethods](../tests/external_calls_test.go) | CallQueueAdapter delegates queue operations to externalcalls.Queue |
| [TestCallRunner_DeclarationAndRun](../tests/external_calls_test.go) | CallRunner resolves call declarations and executes external calls |
| [TestBuild_WiresQueueAndRunner](../tests/external_calls_test.go) | Build initializes the call queue and runner for modules with external calls |
| [TestCallExecutor_RecoversExpiredReplies](../tests/external_calls_test.go) | Call executor recovers expired WaitForReply calls to failed state |
| [TestFindBuiltModule_ReturnsTheModuleBuiltBefore](../tests/kit_test.go) | FindBuiltModule returns the module built earlier by its name |
| [TestFindBuiltModule_ProviderAfterConsumerNamesTheMissingOne](../tests/kit_test.go) | asking for a module built later is an error that names it |
| [TestBuild_ModulesAreBuiltInAppOrder](../tests/kit_test.go) | modules are built in App.Modules order, not in the order of the parts |
| [TestBuild_ModuleWithoutItsPartIsAnError](../tests/kit_test.go) | a listed module without a backend.Module is ErrNoPart |
| [TestBuild_PartOfAnUnlistedModuleIsAnError](../tests/kit_test.go) | a backend.Module of a module not in App.Modules is ErrUnlistedPart |
| [TestBuild_PartWithoutBuildIsAnError](../tests/kit_test.go) | a backend.Module without Build is ErrNoBuildFunc |
| [TestBuild_ModuleErrorIsNamed](../tests/kit_test.go) | a module's build error carries the module name |
| [TestBuild_NeitherCrudNorPartsIsAnError](../tests/kit_test.go) | a module that is neither crud.Module nor Parts is ErrNotCrudModule |
| [TestBuild_PartsAreFoundLikeModules](../tests/kit_test.go) | the parts of a module are found by FindBuiltModule by their name |
| [TestBuild_DepsCarryTheInstallation](../tests/kit_test.go) | Deps carries the zone, tenant, database, ids, events, queue and log |
| [TestBuild_WhatTheAppForgotIsNamed](../tests/kit_test.go) | a missing log, events, API, ids, driver, valid zone or sign-in is a named error |
| [TestBuild_WithoutAddressBuildsNothingAndDeniesAll](../tests/kit_test.go) | without a database address no module is built and everything is denied |
| [TestBuild_NoSignInSaysSo](../tests/kit_test.go) | without Backend.SignIn the log says nobody can enter and every operation is denied |
| [TestBuild_SignInGivesTheSessionAndTheRoles](../tests/kit_test.go) | a chosen sign-in mode gives Authn and an Authorize that refuses a person with no role |
| [TestSignInAccounts_ReachTheModeAfterBuild](../tests/sign_in_accounts_test.go) | a module built before the sign-in gives accounts through the mode that can (auth.GivesSignIn); with none it answers ErrNoAccountGiver |
| [TestDeps_ConnectedBrowsersNeverNil](../tests/sign_in_accounts_test.go) | `Deps.SignedInBrowserCount` is never nil and returns 0 when the app has no sign-in |
| [TestBuild_ModesGetThePiecesAndMakeAdminGivesTheRole](../tests/kit_test.go) | each mode is built with every piece (identities, MakeAdmin, HasAdmin, Built); MakeAdmin makes HasAdmin true; Built finds the app's module |
| [TestBuild_AModeThatCannotBeBuiltStopsTheStart](../tests/kit_test.go) | a mode whose Build fails stops Build with that error |
| [TestBuild_DefaultGrantsGoToTheAuthenticatedRole](../tests/kit_test.go) | DefaultGrants of the modules are ensured on the authenticated role with appkit's own rbac |
| [TestBuildModules_NeedsADatabase](../tests/kit_test.go) | BuildModules without a database is ErrNoDatabase |
| [TestBuildModules_BuildsOnTheGivenDatabaseInOrder](../tests/kit_test.go) | BuildModules builds on the given transaction, in order, and returns Deps that find them |
| [TestBuildModules_ErrorsAreNamed](../tests/kit_test.go) | BuildModules names the failing module and validates the zone |
| [TestApp_RenderHTMLNeedsAName](../tests/kit_test.go) | App.RenderHTML pre-renders the loading card only when the app has a name |
| [TestMount_PublishesTheOperationsThroughTheAPI](../tests/kit_test.go) | Mount publishes the operations through Backend.API |
| [TestMount_AnonymousIsDenied](../tests/kit_test.go) | an anonymous caller is refused with 403 |
| [TestMount_NoAgentsNoMCPEndpoint](../tests/kit_test.go) | without Backend.Agents no MCP endpoint is mounted |
| [TestMount_AgentsSeeWhatTheAppOpened](../tests/kit_test.go) | an entity in OpenToAgents becomes one MCP tool per offered action, and the call runs through crud |
| [TestMount_AgentToolNeedsThePersonsPermission](../tests/kit_test.go) | an agent tool runs only with the person's own permission |
| [TestAgentOperations_RefusesWhatTheAppCannotOpen](../tests/kit_test.go) | OpenToAgents refuses an entity no module holds, or one that offers nothing |
| [TestMount_AgentsWithNothingOpenListNothing](../tests/kit_test.go) | Agents with nothing open list zero tools |
| [TestMount_PublicActionIsMountedPublic](../tests/kit_test.go) | a Public action is mounted with AccessPublic |
| [TestMount_PublicActionNoModuleOffersIsAnError](../tests/kit_test.go) | a Public action no module offers is rpc.ErrPublicNotMounted |
| [TestMount_TheAppsOwnRoutesAndExtraMountsAreMounted](../tests/kit_test.go) | Backend.Routes and the extra mounts are mounted |
| [TestMount_AnExtraMountErrorStopsTheMount](../tests/kit_test.go) | an error from an extra mount stops Mount |
| [TestLeftovers_ServerWarnsAtStart](../tests/leftovers_test.go) | Leftover columns in the database are logged at start and never dropped |
| [TestLeftovers_ServerStartsWhenUncheckable](../tests/leftovers_test.go) | A connection that cannot be checked logs one line and still starts |
| [TestLeftovers_NoSchemaNoCheck](../tests/leftovers_test.go) | An empty schema skips the leftovers check |
| [TestBuild_StoredEntityWithoutMigrationRefusesToStart](../tests/missing_table_test.go) | An entity with a primary key that no migration step creates stops the start, naming module.entity (C15) |
| [TestBuild_StoredEntityWithItsMigrationStarts](../tests/missing_table_test.go) | The same app with its module's migration starts |
| [TestNewSession_CarriesWhatTheAppIs](../tests/session_test.go) | NewSession gives the layout the name, caller, zone, log and the screens in App.Modules order |
| [TestNewSession_ScreensGetZoneIdsAndCountries](../tests/session_test.go) | every module's screens get the zone, the ids and the caller in view.BrowserDeps |
| [TestNewSession_ScreensShareOnePageOfRecords](../tests/session_test.go) | every module gets the same records caller |
| [TestMenu_OrderIsTheOrderWritten](../tests/menu_test.go) | Browser.Menu shows its groups and the screens inside them in the order written |
| [TestMenu_WrongMenuStopsTheApp](../tests/menu_test.go) | a Menu that names an unknown or repeated screen, leaves one out, or has an empty group fails NewSession |
| [TestMenu_OffMenuScreenIsLeftOut](../tests/menu_test.go) | a screen in `OffMenu` exists but is not drawn in the menu (D98) |
| [TestMenu_WrongOffMenuStopsTheApp](../tests/menu_test.go) | `OffMenu` with an unknown screen, a screen also in a group, or without `Menu` fails NewSession |
| [TestNewSession_WhatTheAppForgotIsNamed](../tests/session_test.go) | a missing log, caller, ids, zone, screens part or unlisted part is a named error |
| [TestNewSession_WithoutSignInThereAreNoEntryScreens](../tests/session_test.go) | without Browser.SignIn there are no entry screens, no sign-out and no administration screens |
| [TestNewSession_NobodySignedInGetsTheOpenModesScreensAndTheAdministration](../tests/session_test.go) | nobody signed in: one entry screen per mode open at this door, SignOut, an idle lock, and the users and roles administration first |
| [TestNewSession_SignedInUserComesWithGrantsAndNoEntryScreens](../tests/session_test.go) | a signed-in user comes in Session.User with their grants; no entry screens |
| [TestNewSession_ScreensKnowWhatThePersonMayDo](../tests/session_test.go) | the screens get BrowserDeps.Can with the signed-in person's grants; nobody signed in gets none |
| [TestNewSession_ServerDownIsNotTheEntryScreen](../tests/session_test.go) | when who-am-I gets no answer, Session.ServerDown and no entry screens (D76) |
| [TestMount_EachModeBringsItsOwnRoutes](../tests/kit_test.go) | with SignIn, Mount publishes each mode's own routes and the shared sign-out |
| [TestMount_EverySignedInPersonReadsMe](../tests/kit_test.go) | anyone signed in passes the permission of the crud read me (rbac); without a session it is refused |
| [TestMount_EverySignedInPersonKeepsTheirPreferences](../tests/kit_test.go) | every app with a sign-in mounts webtyp/preferences: anyone signed in reads their own preferences; without a session it is refused |
| [TestMount_WithoutSignInThereAreNoSessionRoutes](../tests/kit_test.go) | Sin `SignIn` no hay rutas de sesión |
| [TestBuild_TrustedIPModeUsesTheAppsRegister](../tests/kit_test.go) | the real trusted_ip mode through appkit: the first administrator reaches the app's register with the setup IP, and each sign-in asks it about the caller's IP |
| [TestBuild_RejectsUnsupportedIndustry](../tests/configurable_test.go) | Build rejects a module that does not support App.Industry with ErrUnsupportedIndustry |
| [TestBuild_EnsuresAppRolesAndModuleUseGrants](../tests/configurable_test.go) | Build ensures App.Roles in access and grants permissions per ModuleUse in rbac |
| [TestBuild_ResolvesModuleUseFromUserRoles](../tests/configurable_test.go) | Build installs crud.SetDefaultUseResolver so CurrentUser.Use reflects the caller's role override per module |
| [TestBuild_RepeatedFailedSignInsRaiseOneAlert](../tests/security_watch_test.go) | ten failed sign-ins from one IP raise one notify alert (security.authn_login_fail_max); a forged token raises one at once |
| [TestFiles_FolderReachesTheFileEntity](../tests/files_location_test.go) | `Locations.Files` = an existing folder → an entity with an `input.ImageFile` field mounts |
| [TestFiles_NoLocationRefusesTheFileEntity](../tests/files_location_test.go) | no `FILES_LOCATION` → the app builds, but an entity with a file field refuses to mount naming `FILES_LOCATION` |
| [TestFiles_MissingFolderStopsTheApp](../tests/files_location_test.go) | a folder that does not exist → `Build` fails naming `FILES_LOCATION` and the path; nothing is created |
| [TestFiles_R2NotBuiltYet](../tests/files_location_test.go) | `r2://bucket` → `ErrFilesR2NotBuilt` until the R2 client exists |
| [TestBrowserFailsStartupWhenRequiredDocumentEngineIsMissing](../tests/document_engines_test.go) | `browser.NewSession` refuses to start if a module requires a document engine missing from `Browser.DocumentEngines`, and succeeds when a matching engine is registered |
| [TestOfflineModuleIsServedToDevices](../tests/offline_test.go) | a module with offline rules is served to devices |
| [TestOfflineNeedsADatabaseThatLogsChanges](../tests/offline_test.go) | offline rules on a database without transactions refuse to start |
| [TestRepeatedWriteRunsOnce](../tests/offline_test.go) | a write sent twice with one key runs once |
| [TestOfflineBrowserModuleIsWhole](../tests/offline_test.go) | an offline browser module gives Offline and Tables, and the app a database and a device |
| [TestOfflineModulesSeeTheOnesBuiltBefore](../browser/offline_deps_test.go) | offline modules are built in App.Modules order and find the ones before them |
| [TestOnlyLocalScreensUseTheDevice](../browser/offline_deps_test.go) | only modules with LocalScreens send their screens to the device |
| [TestOpenForm_OpensTheModuleScreenThatCreatesWithItsStartFields](../browser/openform_test.go) | `BrowserDeps.OpenForm` asks the layout for the form of the module screen that creates records, with the start fields and the permissions of whoever is signed in when it opens (D96) |
| [TestOpenForm_ModuleWithoutCreatingScreenIsLogged](../browser/openform_test.go) | a module with no screen that creates records opens nothing and is logged as `ErrNoCreationForm` |
| [TestOpenRecord_OpensTheModuleFormOnTheRecord](../browser/openform_test.go) | `OpenRecord` opens the module screen's form on the record id, with no start fields (D98) |
| [TestOfflineRulesFindModulesBuiltLater](../tests/offline_test.go) | a rule's Scope finds modules built after it was declared |
| [TestHousekeeping_PurgesExpiredVersions](../tests/housekeeping_test.go) | startup cleanup purges expired crud.Version rows while keeping recent ones |
| [TestHousekeeping_TrimsTheChangeLog](../tests/housekeeping_test.go) | startup cleanup runs changelog.Trim when an offline module is present |
| [TestLocalEncryption_SignOutDestroysKeyWhenQueueEmpty](../tests/local_encryption_test.go) | signing out with an empty offline queue destroys the person's local encryption sealer |
| [TestLocalEncryption_SignOutKeepsKeyWhenQueuePending](../tests/local_encryption_test.go) | signing out with pending offline writes keeps the sealer until another session delivers them once and then destroys it |
| [TestOfflineBrowser_ModuleWithFileFieldMounts](../tests/offline_test.go) | an offline browser module with a file field mounts without crud.ErrNoFileStore |
| [TestBrowserRequiresDeviceWithSignIn](../tests/passkey_device_test.go) | `browser.NewSession` with `SignIn` and nil `Device` returns `browser.ErrNoDevice` |
| [TestSecondFactorReceivesDevicePasskeys](../tests/passkey_device_test.go) | `Browser.SecondFactor` receives `BrowserDeps.Device` carrying `Device.Passkeys()` |
| [TestLocalEncryption_SignInAgainAfterSignOutOpens](../tests/local_encryption_test.go) | signing out and signing in again opens the local database without error |
| [TestDevice_OpenLocalWithoutKeyStartsEmpty](../frontend/local_test.go) | OpenLocal deletes any database whose key was destroyed and starts empty |
| [TestDevice_DestroyLocalDeletesRows](../frontend/local_test.go) | DestroyLocal removes both the database rows and its key |
| [TestServerSchedule_RunsModuleTasks](../tests/schedule_test.go) | backend.Build collects Tasks from modules implementing schedule.Scheduled and starts Runner |
| [TestBrowserSchedule_RunsOnlyWithSession](../tests/schedule_test.go) | browser.NewSession runs Module.Tasks only when a session is open and stops on SignOut |
| [TestBackend_LogsUnindexedReadOnce](../tests/unindexed_read_test.go) | backend.Build wires WithUnindexedReport and logs msgUnindexedRead once per table+columns |
| [TestSession_ServerLinkFromNotices](../tests/server_connection_test.go) | Session.ServerConnection is populated from Device.Notices when it implements view.ServerConnection |
| [TestBuildModules_SetsSignedInBrowserCount](../tests/build_modules_test.go) | BuildModules sets a non-nil Deps.SignedInBrowserCount returning 0 |
