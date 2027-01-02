# Spec notes

Questions about `protocol/PROTOCOL.md` (submodule commit `07a5fc5`, text version
11) found while designing apron-tui. Each entry has the section, the question,
and the interim choice that `docs/DESIGN.md` uses. "Design §" refers to
`docs/DESIGN.md`. An entry is closed by a spec change, an answer from the
spec's authors, or spec text that answers it (cited in the entry), not by a
guess. Numbers are stable: a closed entry keeps its number and moves to
"Closed".

Revised on 2026-12-01 after the reviews in `docs/reviews/`: N9, N14, and N16
closed; N3 rewritten; N2, N5, N6, N8, N13, N15 updated; N18–N23 added.

Revised again on 2026-12-01 after the verification reports
(`docs/reviews/verify-*.md`) and the owner's decisions D1–D3: N4 and N23
updated; N24–N26 added.

Revised on 2026-12-01 with M0.1 (`internal/proto`): N27–N29 added.

Revised on 2026-12-01 with M0.3 (`internal/store`): tests for N2, N5, N24,
N25; N5 and N24 updated; N31–N35 added.

Revised on 2026-12-01 with M0.4 (`internal/store` display modes): second
test for N25; N36 added.

Revised on 2026-12-01 with M1.1a (address normalization, debug log): N40
added; a third test for N29 (`sanitize.JSON`).

Revised on 2026-12-01 with M1.1b (`internal/client`): tests for N7 and
N19; observations for N2 and N19 from the demo and apron-go/11; N41, N42, N43 added.

Revised on 2026-12-01 with M1.1c (`tail`): N44 added; N7 and N17 say how
`tail` shows them.

Revised on 2026-12-01 with M1.2a (token store, token sign-in): test for
N11; N45 added from the demo; N46 and N47 added.

Revised on 2026-12-01 with M1.2b (`tail` token flags, `logout`): test for
N10; N48 and N49 added.

Revised on 2026-12-02 with M1.3b (`login` with a passkey): N52, N53, and
N54 added; `login` tests for N42, N43, N45, N47, and N48.

Revised on 2026-12-02 with M1.3d (conformance adapter): the spec's
`conform_client.py` passes against `apron-tui login` and `tail`, and gives
evidence for N50; N58 added (the adapter's reading of the driver's contract).

Revised on 2026-12-03 with M2.2a (`internal/render`): N75, N76, and N77
added.

Revised on 2026-12-06 with the design for sending files (`/upload`,
`send`): N105 and N106 added; N23 now covers uploads too. After the spec
review of that design: N108 and N109 added; N18 covers uploads; N106
shortened (the save rules moved to Design §8.7); `pipe_write_origins`
renamed `write_origins`.

Revised on 2026-12-06 with M2.2h3 (pause and mute): N110 added; N104
updated (the session tells a thread's own mute from its room's).

Revised on 2026-12-08 with the WebSocket pinger fix: two more tests for
N41.

Checked, not a question: v10 and v11 differ on the wire only in push (§4.9,
with its text in §4's method table and §5.5) and in skipping empty lines on
byte streams (§1). `git diff protocol-v10 HEAD -- PROTOCOL.md` shows only
editorial changes elsewhere.
Observed 2026-12-05 with `apron-tui check`: the apron-go/10 server now sends
`apron: 11` (agent `apron-go/11`), and so does the demo
(`apron-cloudflare-demo/11`). In `../apron-server-go`, v11 came in with
`dfaf4c0`; the last v10 commit is `3312b89`. The aprond commit in
`handcheck/handcheck.conf` (`3b08304`) is after it and speaks v11, so hand
checks of v10 behavior need `3312b89`.

Target moved to v11 on 2026-12-05 (the user): every server we use speaks
it, and v10 stays accepted without a warning, as one code path serves both.
The friend's server is called apron-go/11 from then on; earlier `observed:`
notes keep apron-go/10, its name when they were made. A check of v10
behavior can now only be made on a local aprond at `3312b89`. v10 gets no
warning, though §3.1 says a client SHOULD warn when `apron` differs from its
own (DESIGN §1). The submodule moved
from `07a5fc5` to `52d7bd6` (shazow/apron #136, #146–#148, #150). Changes to
PROTOCOL.md, all in push (§4.9), none used here: the trigger `unread` (a
push at each change to the unread count, carrying `read` when a read cursor
moves, so other devices close their notifications), `message` optional in
a payload, and `push_unregister` with `kind` and no `url` removing all of a
user's registrations of that kind. Outside PROTOCOL.md: a new recipe
(welcome lobby), the trusted federation and bot recipes revised, the
reference servers' error messages, DEVELOPMENT.md, and schema, conformance
(server driver) and `tests/fixtures/push.json` additions for push; none is
used here. No new question.

The submodule moved from `52d7bd6` to `ce27370` on 2026-12-28 (shazow/apron
#149, #152–#161, #163, and FAQ edits). Changes to PROTOCOL.md: in push
(§4.9), none used here, the trigger `reactions` and more records in a
`"full"` webhook call; a request `id` can be derived from the operation, and
a new operation needs a new `id` also after a restart (§1.2, §2.4; ours are
random); an extension can define rules that refer to roles (§3.3.4, §5.3),
which give no permissions by themselves. New extensions:
`ext:push_filters`, `ext:suggest_reactions`, and the drafts
`ext:text_reactions` and `ext:access`. `ext:permissions` gained
`delete_any` (N175), and `ext:emoji` a line on text reactions. Outside
those: recipes, the FAQ, instructions for agents, descriptions in the
schema, the server driver of the conformance tests, and a request `id` in
`tests/fixtures/push.json` (read by `TestServerFramePushShapesDecode`,
which still passes); none of these changes affects us. No new question;
N105, N106, N126 and N175 say what the extensions answer of them.

## Tracker

One row per entry. **How** says how the entry can be resolved: *observe*
(check real behavior on apron-go/11 and the demo; records evidence but does not
close the entry), *upstream* (needs the spec's authors), or *ours* (the spec
leaves it to the client; our interim answer stands unless the spec changes).
**Matters in** is the first milestone whose code depends on it. **Test** names
the test that pins the interim behavior (`TestNxx_...`), filled in when written.

| ID | Question (short) | How | Matters in | Test | Status |
|---|---|---|---|---|---|
| N1 | Terminal cannot isolate text direction | ours | M0 | `TestN1_AllBidiControlsRemoved`, `TestN1_ViewShowsPlaceholders`, `TestN1_BannerHasNoBidiControls` | open, interim; the view overlay's placeholders done for the message's text (M2.4f2); a banner's text, which the desktop lays out, the same (M4.5a) |
| N2 | Room records without `log_id` | observe | M0 | `TestN2_RoomRecordWithoutLogIDReplaces` | observed: demo (`apron-cloudflare-demo/11`) and apron-go/11 send `log_id` on every `room_list` record, 2026-12-01; still open |
| N3 | `latest_log_id` below our checkpoint | upstream | M1 | `TestN3_HeadBelowCheckpointResets`, `TestN3_StaleLatestDoesNotReset`, `TestN3_ReadOfOldLogDroppedAfterRestart`, `TestN3_QueuedReadsOfTwoEpochsNotMerged`, `TestN3_MarkOfOldLogDropped`, `TestN3_EpochChangesOnlyAtRestartAndAccountChange`, `TestN3_EpochKeptAcrossReconnectAndSameAccountChange`, `TestN3_GuestReconnectIsAnotherAccount`, `TestN3_EpochOfTrackedRoomAndJoin`, `TestN3_EpochsUniqueAcrossSessions`, `TestN3_ViewSumIncludesEpoch`, `TestN3_SaveTakenDropsOldEpoch`, `TestN3_MarkOfRoomWithoutReadStateNotDropped`, `TestN3_MarkUserChecked`, `TestN3_DroppedMarkKeepsThreadMark`, `TestReadAtDirectEpochAppliesWhenSettled`, `TestReadWaitsForTheViewOfTheUnreadsEpoch`, `TestN99_EditedReadOfOldLogDropped`, `TestN99_EditedReadOfOldAccountDropped`, `TestN99_EditedMentionWaitsForTheViewOfTheUnreadsEpoch`, `TestReadKeepsEpochBeforeTheNextUnread`, `TestMarkDroppedSaysMarkAgain`, `TestMarkKeyDroppedSaysMarkAgain`, `TestMarkDroppedEarlierAskSaysNothing`, `TestMarkWithoutViewSendsTheUnreadsEpoch`, `TestServerCursorStates`, `TestServerCursorJoinedRestart`, `TestReadRoomHeadAndFloor`, `TestN96_ReadRoomOtherLogAtJoinDuringWait` | open, interim; M3.8a1: the server's read cursor is dropped with the old log, and until `R` starts again; M3.10h: also for a room read without joining, by the head of any history reply |
| N4 | How long a server remembers a request `id` | upstream | M2 | `TestN4_ResendOnlyWithin60s`, `TestN4_SleepCountsOnTheWallClock`, `TestFailWords`, `TestN4_MayBePostedWarns`, `TestAdoptUnconfirmed`, `TestAdoptOtherUser`, `TestAdoptAtSignedOutEvent`, `TestSignInOtherUserDropsQueued`, `TestSignInOtherUserDropNoticeMayHaveBeenSent`, `TestN4_UnconfirmedIntentChecked`, `TestN4_StalledRowlessResentAfterDrop`, `TestRoomChangeFailed`, `TestCreateEndTexts`, `TestThreadEndTexts`, `TestInviteRemoveFailed` | open, interim; a rowless entry stalled with the server heard since its write is dropped at 30 s instead of kept for a same-id resend (fix-stalled-command-no-row, 2026-12-20); a write that sets state is checked before the 60 s rule, so one already done is done however late, and one changed meanwhile after a write may have been applied (refactor/outbox-writes, 2026-12-16); a UI sign-in as another user drops the queue, and its notice says how many may have been sent (2026-12-09); M2.3b2: an `Expired` post, and one written before an `OtherUser` failure, reads `may not have been sent` in its row; `OutboxEntry.MayBePosted` stays through a retry (except on an `OtherUser` failure over one of its own, which takes its own failure's mark: a refused post loses it, fix/failed-post-resent, 2026-12-20), the queued row says `it may have been posted already`, and `e` and `d` say to check the room before sending the text again, which takes a new `id`; second proposal added 2026-12-08: the request `id` (or a client nonce) in the message record; observed: aprond (`3b08304`) posts once a post resent with the same `id` after its result was lost with the connection, as the same account (`TestIntegrationOutbox`), and a guest on an aprond without sign-in schemes gets a new `user_id` on every connection, 2026-12-08; a `/create`, `/thread`, `/invite`, `/remove`, `/rename` or `/topic` with no usable answer says `it may have <did> already` first in the status bar (not a `/rename` or `/topic` that expired, whose check did not find exactly that value or had no record to read; a server without `rooms` now says it last, N146; fix-rename-lost-reply-words, 2026-12-23) |
| N5 | Eviction when the lower bound advances | upstream | M2 | `TestN5_RecordsBelowFloorIgnored`, `TestMoveBelowDestinationFloorNoGhost`, `TestN15_BufferedBelowFloorDropped` | open, interim |
| N6 | Default room without `rooms` | ours | M1 | `TestN6_PartialListingAddsRooms`, `TestN6_ProbeRoomsReachRoomList`, `TestN6_ProbeFindsRooms`, `TestN6_ProbeUnsupported`, `TestN6_ProbeFollowsServerFrames`, `TestN6_ProbeDroppedWhenRoomsAppear`, `TestN6_ProbeThenRoomsResumes`, `TestTailerPartialListingNoLostRoom`, `TestN6_RoomlessHistoryMovesToFirstRoom`, `TestN6_RoomlessHistoryMovesOnProbe`, `TestN6_RoomlessDraftMovesToFirstRoom`, `TestN6_ParkedAndRoomlessDraftsJoined`, `TestN6_RoomlessDraftUndoSteps`, `TestN62_AddServerFollowsOnlyFirstList`, `TestN6_OversizedProbeHalvesThenGivesUp`, `TestN6_HalvedProbePageApplies`, `TestN6_OtherCloseKeepsProbeLimit`, `TestN6_GivenUpProbeNotSentWhenHistoryReturns`, `TestN6_TimedOutProbeOversizedHalves`, `TestN6_ProbeHalvingAndGiveUpLogged`, `TestN6_IdentityChangeKeepsProbeLimit`, `TestN6_DroppedProbeNotHalved`, `TestN6_HalvedProbeKeepsLimitAfterSuccess`, `TestN6_TimedOutProbeSmallReplyNotHalved`, `TestN6_TimedOutThenDroppedProbeNotHalved`, `TestN6_ProbePastRoomLimit`, `TestTailerFindsRoomWithoutRowAndWatchesIt` | open, interim; no server without `rooms` known (demo, apron-go/10 and /11 all have it); a page with more records than its `limit` is not refused (no count check, the user's choice 2026-12-18) |
| N7 | Edit vs. other later snapshots ("(edited)") | upstream | M1 | `TestN7_ClassifyLaterSnapshots`, `TestN7_PaneEditedAlone` | open, interim |
| N8 | Default port in the server's origin | ours | M1 | `TestN8_OriginDropsDefaultPort` | open, interim |
| N10 | No request ends a session | upstream | M1 | `TestN10_LogoutIsLocalOnly`, `TestLogoutStateWithoutAccount`, `TestLogoutUnreadableAccount`, `TestLogoutAccountGoneStateStays`, `TestLogoutAccountListUnwritable`, `TestLogoutForcedPastSignInStateOnly`, `TestN10_LogoutGuestWithoutToken`, `TestN10_LogoutGuestCases` | open, interim |
| N11 | Token rotation across processes | upstream | M1 | `TestN11_ConcurrentSignInsRotateNewestStored`, `TestN49_EphemeralSameTokenNoWarning` | open, interim; observed: a local apron-go/10 (aprond at its last v10 commit) sends the token it was given back unchanged in every token sign-in (no rotation there), 2026-12-02; but a passkey sign-in on a connection signed in with a token ends that token's session and gives a new token (N59), 2026-12-02; the demo not observed |
| N12 | Thread has no link to a message | upstream | M3 | `TestN12_ThreadOpensReplying` | open, interim |
| N13 | History pages vs. 256 KiB frame size | observe | M2 | `TestN13_OversizedPageHalvesLimit`, `TestN13_MinLimitFailsWithOthersPending`, `TestN13_OneLimitPerRoom`, `TestN13_ReportedAfterEarlierFailure`, `TestN13_RetryWaitsForListing`, `TestN13_PageLoadHalves`, `TestN13_PageLoadAtMinFailsWithOthersPending`, `TestN13_HalvedLimitCapsCatchUp`, `TestN13_WatchedAtMinGoesFirst`, `TestN13_LoadHalvingReachesRecovery`, `TestN13_TimedOutRecoveryOversizedHalves`, `TestN13_TimedOutPageLoadOversizedHalves`, `TestN13_TimedOutRequestSmallReplyNotHalved`, `TestN13_TimedOutRecoveryAtMinFailsTooLarge`, `TestN13_TimedOutPageLoadAtMinFailsTooLarge`, `TestN13_TimedOutRequestsBounded`, `TestN13_ForgottenRequestNotSuspect`, `TestN13_CompletedRecoveryClearsTimedOutSuspect`, `TestN13_AppliedPageLoadClearsTimedOutSuspect`, `TestN13_OtherRowFailureKeepsReason`, `TestN13_HeldLoadTimedOutAtMinFails`, `TestN13_PendingAndTimedOutReportOnce`, `TestN13_TimedOutThenPendingHalvesOnce`, `TestN13_EvictedRequestNotSuspect`, `TestN13_OtherDropsClearSuspects`, `TestN13_OtherRowPageKeepsTimedOutLoadSuspect`, `TestN13_CompletionWithoutReplyKeepsSuspect`, `TestN13_HeldRoomTrackedAgainIsFailed`, `TestN13_FailedMarkBeforeTooLargeReport`, `TestReadRoomTooLarge`, `TestReadRoomTooLargeAskedOffline`, `TestReadRoomTooLargeOtherAccount` | observed: a local apron-go/11 (apron-server-go `3b08304`) sends a 200-record page of 8 KB messages as one frame above 1 MiB, 2026-12-02; the same server ended a page past about 4 MB (41 records of 100 KB), 2026-12-15; the friend's server (apron-go/11) and the demo not checked; open, interim; M3.10h: also for a room read without joining |
| N15 | Buffered records at or below H | upstream | M2 | `TestN15_BufferedAtOrBelowHNotRedelivered` (dropped at completion); `TestN15_BufferedBelowFloorDropped` (below the floor); `TestRecordAfterHIsBuffered`, `TestPB1_LiveBeforeListingIsBuffered` (above H, applied) | open, interim; changed in M2.1d2: records at or below H no longer apply |
| N17 | Where a transient notice sits | ours | M2 | `TestN17_NoticePlacement`, `TestN17_NewerCountsMessageAboveNotice`, `TestN17_TailHeldNoticeShowsTimeHandled` | open, interim |
| N18 | Deduplicated result repeats `write_url`? (`pipe`, `/upload`, `send`) | observe | M4 | `TestN18_UploadWithoutWriteURL`, `TestN18_SeveralFilesAddresses`, `TestIntegrationSeveralFiles` | open, interim; for `/upload`, no save that adds an `upload`: the file is tried again as a new message (the user, 2026-12-29; M4.2a9); built (M4.2a2): a result with no `write_url` ends the upload, nothing dialed; the message left empty is deleted (M4.2a8); the try is built (M4.2a9, `TestN108_TryAgainIsNewMessage`); several files: the addresses are theirs in order, and another count of them, or one `write_url` for two of them, fails every one (M4.2b2; the user, 2026-12-31); observed: aprond (`b9ca7aa`) gives them in the request's order, 2026-12-31; observe the demo |
| N19 | Later `server` frame changes capabilities? | observe | M1 | `TestN19_LaterServerFrameAddsRooms`, `TestPM3_LaterFrameAddsRoomsAndHistory`, `TestPM3_HistoryAppearsListsAgain`, `TestN73_HistoryAppearsDuringListing`, `TestRoomsAppearKeepTipped`, `TestTailerRoomsAfterNoRoomList`, `TestPM3_HistoryGoesStopsRequests`, `TestRoomsBackRecoversLiveRoom`, `TestServerLogCapabilitiesChanged`, `TestN19_CapabilitiesNotComparedBeforeLive`, `TestN19_RoomlessReducedFrameLogsEachConnection`, `TestServerLogCapabilitiesComparedRaw`, `TestN19_ReducedFirstFrameCatchesUpAgain` | observed: no second `server` frame after guest sign-in on the demo (`apron-cloudflare-demo/11`) or apron-go/11, 2026-12-01; the friend's server (apron-go/11) not checked yet; documented, not observed: aprond's SERVER.md (apron-server-go `3b08304`) says a server without guests (`--disable-guests`, or a sign-in allowlist) sends a reduced frame before sign-in and the whole one after it |
| N20 | "Starts again from that bound" | upstream | M2 | `TestN20_FloorPastCheckpoint` | open, interim |
| N21 | Who expands `@&role` into mentions | upstream | M3 | `TestN21_RoleSentAsText` | open, interim; the input shows `@&role` plain and sends it as text, with a member of that name too, M3.3a1, 2026-12-19 |
| N22 | `~server` notice for an unjoined room | observe | M2 | `TestN22_UnlistedServerNoticeLogged` | open, interim |
| N23 | Is `write_url` always same-origin? (`pipe`, `/upload`, `send`) | observe | M4 | `TestN23_WriteOnlyToTheServersOwnOrigin` | open, interim; the write of a file checks it (M4.2a1); a message left empty by a refusal is deleted (M4.2a8); `write_origins` with M5 (the user, 2026-12-30); observed: aprond (`b9ca7aa`, 2026-12-29) gives one on its own origin; observe on the demo and apron-go/11 |
| N24 | When a backward history page is invalid | upstream | M0 | `TestN24_BackwardNewestPageWithMoreIsValid`, `TestN24_BackwardPagePastBeforeIsInvalid`, `TestN24_ForwardLastPagePastBeforeAccepted` | open, interim |
| N25 | `reply_to` snapshot as a pane message? | ours | M0 | `TestN25_EmbeddedSnapshotIsNotDelivered`, `TestN25_EmbeddedSnapshotIsNotARow`, `TestN25_QuoteTapOnSnapshotSelectsReply`, `TestN25_QuoteTapOtherRoomSaysWhich`, `TestN25_HasRowAgreesWithView`, `TestN25_HasRow` | open, interim |
| N26 | Bounding control-function counts | upstream | M4 | — | open, interim |
| N27 | Server frames with `method` + `id`, `"id": null`, or a bad `result` | ours | M0 | `TestN27_MethodWithIDIsNotification`, `TestN27_NullIDIsAbsent`, `TestN27_InvalidReplyFailsPendingCall` | open, interim |
| N28 | Leading zeros in `log_id` | ours | M0 | `TestN28_LeadingZeroRejected` | open, interim |
| N29 | Duplicate names, invalid UTF-8 in frames | ours | M0 | `TestN29_DuplicateNames`, `TestN29_InvalidStringsBecomeReplacementChar`, `TestN29_JSONInvalidStringsBecomeReplacementChar`, `TestN29_RoomRecordWithOddStringIsKept`, `TestN29_OddRoomRecordWithoutLogID`, `TestN29_RoomTitleWithLoneSurrogate`, `TestN29_SidebarDrawsOddTitle`, `TestN29_BodyUnknownWrittenBackOrRefused` | open, interim |
| N30 | What "the same name" means | ours | M0 | `TestN30_SameDisplayedNameSharesKey`, `TestN30_StandInFormSharesKey` | open, interim |
| N31 | Which form of an emoji that differs only in U+FE0F is shown | ours | M0 | `TestN31_EmojiFormFromEarliestSet` | open, interim |
| N32 | A snapshot with `log_id` below its `message_id` | ours | M0 | `TestN32_SnapshotBelowMessageIDDropped` | open, interim |
| N33 | Reaction order "as first appeared" vs compaction | upstream | M0 | `TestReactionOrderByLeastLogID` | open, interim |
| N34 | Floor and embedded `reply_to` snapshots | upstream | M0 | `TestN34_EmbeddedSnapshotBelowFloorInstalls` | open, interim |
| N35 | `member_count` without a truncated list; `members: null` | upstream | M0 | `TestN35_MemberCount`, `TestN35_NotJoinedCount`, `TestN35_NotJoinedCountsUsers`, `TestN35_NotJoinedThreadCountsUsers`, `TestSwitchNJRowCount`, `TestN35_TotalAnyOrder`, `TestN35_PeopleRoomMoreFollows`, `TestN35_TotalFollowsMemberships`, `TestN35_BadMemberCount`, `TestN35_PeopleRoomMoreYourNewID`, `TestN35_PeopleRoomMorePastOldIDs`, `TestMemberListTotalOlderMembership`, `TestMemberListRepeatedCount`, `TestN35_MembersAsked` | open, interim; the rooms and threads not joined: the distinct valid `user_id`s of `members` without removed accounts (N74), or `member_count` when larger; the switcher's count draws it (M3.1d5) |
| N36 | Where a moved or late-edited message sits in the pane | ours | M0 | `TestN36_MovedMessageSortsByMessageID` | open, interim |
| N37 | Memory caps that drop records inside a segment | ours | M0 | `TestN37_ReactionSetsPastLimitCountedNotKept`, `TestN37_ReactionCountedThenKept`, `TestN37_MemberListCut`, `TestN37_ForgottenMoveCanGhost`, `TestN37_ViewCountsNotKept`, `TestN37_ReactionEmojisPastLimitDropped`, `TestN37_ReactionEmojisCutOnlyPastCap`, `TestN37_ReactionEmojiDedupeLinear`, `TestN37_ReactionEmojiKeySetLookupOneStep`, `TestN37_ReactionEmojisCutSetReplaces`, `TestN37_UserSet`, `TestN37_UserSetForgotten`, `TestN37_OlderRecordAfterNewer`, `TestN37_ReactionCutSetFails`, `TestN37_DroppedMembershipMovesNoCount`, `TestN37_CutListMoreInRoomName` | open, interim; M3.6a1 (B4): the store marks a set cut or counted as it applies the record, and a reaction on it fails `SetCut`; a set a trim or an eviction drops later reads as held (a known gap, DESIGN §9.10), and a reaction on it is refused where history can be loaded and the set may be behind (N179) |
| N38 | The byte budget is not a hard bound | ours | M2 | `TestN38_OverBudgetReported`, `TestEvictKeepsForwardFillOfRetry`, `TestEvictAfterFrames` | open, interim |
| N39 | A room in both `joined` and `left` of one result | upstream | M2 | `TestN39_JoinedWinsOverLeftInRoomList`, `TestN39_LeftWinsInRoomUpdate`, `TestN39_LeftWinsInRoomUpdateRoomList` | open, interim |
| N40 | What "compared after normalization" covers | upstream | M1 | `TestN40_OneKeyPerServer` | open, interim |
| N41 | `server.ping` of 0 or less | ours | M1 | `TestN41_PingZeroIsNoPing`, `TestN41_StoppedPingerKeepsWriteInProgress`, `TestN41_StoppedPingerSendsNoMore` | open, interim |
| N42 | `auth` result without `you` and without an error | upstream | M1 | `TestN42_AuthResultWithoutIdentitySignsOut`, `TestN42_LoginResultWithoutIdentity`, `TestN42_LoginDirectRefused` | open, interim |
| N43 | An id-less error before the `server` frame | upstream | M1 | `TestN43_CapacityErrorThenClose`, `TestN43_BareCapacityErrorThenClose`, `TestN43_BareNoticeThenServer`, `TestN43_LoginServerAtCapacity` | open, interim |
| N44 | What `#name` names when titles collide | ours | M1 | `TestN44_RoomFilterAmbiguousTitle`, `TestN44_TitleJoinedLaterPrints`, `TestN44_TitleNoMatchSaidOnce`, `TestN44_TitleJoinedTwiceLaterExits`, `TestN44_RoomListResolution`, `TestN44_LaterListings`, `TestN44_RoomListHostile`, `TestN44_AmbiguousTitleSaidOnce`, `TestN44_AmbiguousTitleOnceOverServer`, `TestN44_RoomListChurnKeepsNoTitles`, `TestN44_ResolvedByTitleStatusLinesFollowFilter`, `TestN44_PartialListingNoMatchSilent`, `TestN44_RoomlessPartialListingSaysNoMatchOnce`, `TestN44_ResolvedByTitleResumeSavesOnlyTailed`, `TestN44_TitleRematchedAfterLoss`, `TestN44_TitleLostSaysJoinHintOnce`, `TestN44_TitleLostTwoRoomsExits`, `TestN44_LossKeepsIDMatchAndPartial`, `TestN44_TitleLostAtRoomListOrder`, `TestN44_JoinJoinedNameBeforeListedID`, `TestN44_JoinBeforeLiveWaitsForTheRoomList`, `TestJoinBeforeLiveDropUsesTheListing`, `TestJoinBeforeLiveDropLooksUp`, `TestKnownRoomJoinAgainWhileItsAskOutlivesLive`, `TestKnownRoomJoinText`, `TestKnownRoomJoinTextReachesTheRoom`, `TestKnownRoomJoinAfterAWait`, `TestKnownRoomJoinByTitle`, `TestN44_ListingRefusedSaysNameByID`, `TestN44_ListingRefusedLineCases`, `TestN44_ListingRefusedThenListedResolves`, `TestN44_ListingRefusedLineSanitizesName`, `TestN44_RoomlessThenRefusedSaysBothLines`, `TestN44_RefusedAfterJoinPromise`, `TestN44_RelistRefusedCorrectsPromise` | open, interim; `/join` (M3.1d3, 2026-12-18): the joined rooms first, by ID then by name, then the listing of the rooms not joined, by ID then by title (the user's decision, the slice's B4); between the two, a known room or thread not joined by its exact ID (M3.10d, B15, the user's decision, 2026-12-23); while the connection is up but not live, only the joined rooms are looked in: the known rooms and the listing wait for Live, or for the connection's end (fix-join-before-live-listing); two matches at a step say `matches 2 rooms: use the room_id`; the `o` view opens a known room by its ID and names no `/join <room_id>` (M3.10j1) |
| N45 | Demo denies a token on a connection without `Origin`? | observe | M1 | `TestN45_TokenSignInSendsNoOrigin`, `TestN45_PasskeyFinishSendsNoOrigin` | observed: the demo (`apron-cloudflare-demo/11`) answers an unknown token with `denied` "This connection sends no Origin; passkeys need a configured origin", 2026-12-01; a valid `/invite-device` token signs in without `Origin` on the demo and on apron-go/10 (2026-12-01). A webauthn begin without `Origin` gets `external` alone (no `public_key`) on both, 2026-12-01. The passkey finish with `code` without `Origin` signs in on a local apron-go/10 (aprond at its last v10 commit), 2026-12-02; on the demo not observed yet (the code sends none: `TestN45_PasskeyFinishSendsNoOrigin`, and on a redialed connection `TestLoginSilentConnectionRedials`, `TestN54_FinishRetriedAfterLostReply`). A local apron-go/11 binds an email sign-in's token to the `Origin` of the connection that signed in, 2026-12-02 |
| N46 | A stored token when `token` is only in `server.signup` | upstream | M1 | `TestN46_TokenInSignupOnlyIsSent`, `TestN46_LoginTokenInSignupOnly` | open, interim |
| N47 | A result's `token` when the server offers no `token` scheme | upstream | M1 | `TestN47_TokenFromServerWithoutTokenScheme`, `TestN47_TokenNotOfferedNotKept`, `TestN53_TokenNotOfferedStoresNothing`, `TestN47_GuestTokenNotOfferedKeepsGuest` | open, interim |
| N48 | `name` on a sign-in to an existing identity | upstream | M1 | `TestN48_TokenSignInSendsName`, `TestN48_PageFinishSendsName`, `TestN48_LoginTokenSendsName`, `TestN48_AddPasskeySendsNoName` | open, interim; observed: a local apron-go/10 (aprond at its last v10 commit) ignores `name` on a token sign-in to an existing account (`you.name` unchanged) and uses it for the account a passkey registration makes, 2026-12-02; the demo ignored `name` for a guest, 2026-12-01 |
| N49 | A session that does not save a returned token | ours | M1 | `TestN49_EphemeralNewTokenWarns`, `TestN49_EphemeralSameTokenNoWarning`, `TestN49_RefusedSaveNoSaveHint` | open, interim |
| N50 | How `iss` is compared with `external.issuer`, and a redirect without `iss` | upstream | M1 | `TestN50_IssuerComparison`, `TestN50_MissingIssAccepted` | open, interim; conform: in `conform_client.py` `external.A1.resource` (`-v` log), a page on another port with `issuer` its origin, without a path, and `iss` equal, is redeemed, 2026-12-02. An issuer with a path and a redirect without `iss` are not exercised; `external.A1.iss` skips (it is for token endpoint clients) |
| N51 | An unescaped URL in the redirect's query | ours | M1 | `TestN51_UnescapedIssInPaste` | open, interim |
| N52 | Lifetime and reuse of `external.url` | upstream | M1 | `TestN52_NewAttemptReusesPageURL` | open, interim |
| N53 | A passkey sign-in on a server that does not list `token` | upstream | M1 | `TestN53_NoTokenStoresNothing`, `TestN53_TokenNotOfferedStoresNothing`, `TestN53_UISignInNeverAdopts` | open, interim; the UI never adopts the finish connection (M2.3d2) |
| N54 | A finish whose reply was lost | upstream | M1 | `TestN54_FinishRetriedAfterLostReply`, `TestN54_RedialFailsAfterLostReply`, `TestN54_PageFinishKeptAfterCancelKey`, `TestLoginRegisterFinishKeptAfterCancelKey`, `TestN54_SignInKeptAfterSIGINT`, `TestN54_TwoPressesInOneReadAsSignedIn`, `TestN54_PressesAsSignedInElsewhere` | open, interim |
| N55 | When a token is "the only way back" | upstream | M1 | `TestN55_RotationNoHint`, `TestLoginTokenInvite`, `TestLoginGuestWithTokenOnlyWayBack`, `TestSignInOutcomeNotes`, `TestSignInFromWelcome`, `TestLoginInterruptKeepsNewToken`, `TestLoginSecondSIGINTKeepsGuestToken`, `TestN55_StoreFailureWarnsLost`, `TestN55_CancelAtReplaceQuestionWarnsLost`, `TestN55_CancelKeyDuringLockWaitKeepsNewToken`, `TestLoginReplaceCancelKeyDuringLockWait`, `TestLoginReplaceQuestionCancelKeys`, `TestLoginSignalAfterYesWithSecondQuestionCancels`, `TestLoginSignalAfterYesWithUnreadableFileCancels`, `TestN55_CancelKeyBeforeQuestionKeepsNewToken`, `TestN55_PressBeforeQuestionSaysSavingAndAsks`, `TestN55_SIGTERMOpensNoQuestion`, `TestN55_GuestSavingLineOnce`, `TestN55_SaveFailsAfterPress`, `TestN55_NoTerminalAfterPressAndEnd`, `TestStoredSignInIsSavedOnce` | open, interim; the UI shows it too (M2.3d2); kept on Ctrl+C while stored (2026-12-09); and on a cancel key in the lock wait, the question still asked (2026-12-20) |
| N56 | `action: "register"` and `server.signup` | upstream | M1 | `TestN56_RegisterWithWebauthnInAuth` | open, interim; observed on a local apron-go/10 (aprond at its last v10 commit), 2026-12-02: with `webauthn` in `signup`, `--register` without an account makes one; with `signup` empty (`--disable-guests --webauthn.guest-first`), the begin is refused with "Sign in as a guest, or present an invitation, before adding a passkey"; the demo not observed |
| N57 | The finish result of a passkey addition | upstream | M1 | `TestN57_AddFinishOtherUserChangesNothing`, `TestN57_AddRedialSignsInFirst` | open, interim; observed: on a local apron-go/10 (aprond at its last v10 commit), after the passkey sign-in N59 needs, the finish of an addition returns `you` as the same user and a token; the server then lists two passkeys, and the stored token is the account's one live session, 2026-12-02; the demo not observed |
| N58 | The conformance driver's adapter contract: when `done` for `redirect` goes out, and `rp_id` for a client that runs no ceremony | upstream | M1 | `TestN58_DoneBeforeHandover`, `TestN58_ReadyDeclaresRPID` | open, interim |
| N59 | A passkey addition that needs a recent passkey sign-in (`data.reauthenticate`) | upstream | M1 | `TestN59_AddToPasskeyAccountSignsInFirst`, `TestN59_AddReauthenticateSignsInAndAddsAgain`, `TestN59_AddReauthenticateOnce`, `TestN59_PasskeySignInRemembered`, `TestN59_PasskeyKeptForSameUser`, `TestN59_SavingSameUserKeepsPasskey`, `TestN59_SignInTokenStoredBeforeRegister`, `TestN59_RedialAfterSignInSignsInAgain`, `TestN59_SignInBeginRefusedGoesOn`, `TestN59_PlainSignInReauthenticateIsRefusal`, `TestN59_LoginTokenSameUserKeepsNote`, `TestN59_NotePasskeyAccountChanged`, `TestN59_RedialOtherUserAddsNothing`, `TestN59_CancelDuringSignInBeginQuits`, `TestN59_RefusalAfterRedialAfterRefusal`, `TestN59_RegisterCancelKeyDuringLockWait`, `TestLoginRegisterFinishKeptAfterCancelKey`, `TestN59_RegisterSavingLineOnce`, `TestN59_RegisterSignalDuringLockWait`, `TestN59_PressBeforeRefusalCancels`, `TestN59_SaveErrorShownAfterSIGINT`, `TestN59_SaveErrorShownAfterPress`, `TestN59_RedialLockWaitCancels`, `TestN59_PressAsOtherUserSignsIn`, `TestN59_NoHoldAtSecondLink`, `TestBrowserPasskeys` (build tag `browser`) | open, interim; observed: a local apron-go/10 (aprond at its last v10 commit) refuses the finish of an addition to an account with a passkey, after a token sign-in, with `denied` and `data: {"reauthenticate": true}`, 2026-12-02; the same on a local apron-go/11 (aprond at `b9ca7aa`), 2026-12-28 |
| N60 | A signal for a planned restart, and where to reconnect | upstream | M2 | `TestN60_PlannedRestartReconnectsAtOnce`, `TestN60_RetryAfterZeroReconnectsAtOnce`, `TestN60_PlannedBeforeLiveBacksOff`, `TestN60_RepeatedRestartBacksOff`, `TestN60_FailedWriteAfterRetryAfterZeroNoWait` | open, interim; observed: on the demo and a friend's apron-go/10, drops with pings answered right before; one apron-go/10 drop was `write: broken pipe` 58 min in, no close code seen yet; the conformance driver closes with 1012, 2026-12-02 |
| N61 | How long an id-less `retry_after` applies, and whether a user's reconnect may skip it | upstream | M2 | `TestN61_RetryAfterExpires`, `TestN61_LatestRetryAfterWins`, `TestReconnectNow`, `TestReconnectCommand`, `TestStateBrief`, `TestStateBriefDeadWithinRetryAfter`, `TestN61_RetryAfterWaitOffersSkip`, `TestN61_FailedWriteWithinRetryAfterWaits`, `TestN61_FailedWriteAfterRetryAfterExpired`, `TestN61_OtherEndsWithinRetryAfterWait`, `TestN61_LockBusyWithinRetryAfterWait`, `TestN61_NotAnApronServerWithinRetryAfterWait`, `TestN61_NotAnApronServerBeforeSignInEnds`, `TestN61_EmptyErrorMessageStillSaysWhy`, `TestN61_TailRetryAfterWholeSeconds`, `TestN61_CheckRetryAfterWholeSeconds`, `TestN61_SignInDialRetryAfterWholeSeconds` | open, interim; M2.4d, 2026-12-12: the status bar offers the skip during the wait (`Ctrl+T now`, and `/reconnect`), with the error's message as the reason (kept by the user after the spec review, 2026-12-12); 2026-12-18: every Closed end inside the wait keeps it; a busy lock keeps its own message (the user's choice) |
| N62 | A `denied` or `unsupported` reply to `room_list` after sign-in | upstream | M2 | `TestN62_RoomListDeniedSignsOut`, `TestN62_AddServerFollowsOnlyFirstList`, `TestN62_UnsupportedListingUntracksRooms`, `TestN62_JoinLeaveSentWithoutListing`, `TestN62_LearnedCapCountsListedRows`, `TestN62_RelistRefusedKeepsTheListing`, `TestN62_TailRefusedListSaysNotLoaded`, `TestN62_TailRefusedListOverServer`, `TestN62_RefusedRelistingAllDirectSendsList` | open, interim; live without a listing, a join or leave is sent unchecked (M3.1d1, found by its second code review); a one-room relist (N164) answered `unsupported` or `denied` leaves the listing as it is and stops relists on that connection |
| N63 | Where `tail` starts a room without a saved position | ours | M2 | `TestN63_StartAtHeadNoRequest`, `TestVP4_OverflowAtHeadPagesDropped` | open, interim |
| N64 | Order of live records across kinds | upstream | M2 | `TestReactionsAndMembershipsMoveC` | open, interim |
| N65 | `retry_after` on `history` during a recovery or a page load | ours | M2 | `TestN65_ShortRetryAfterWaitsAndRepeats`, `TestN65_LongRetryAfterShowsLiveThenRecovers`, `TestN65_ManyWaitsFail`, `TestVP4_OverflowDuringWaitTakesNewID`, `TestN65_PageLoadRetryAfter`, `TestN65_PageLoadErrorEndsRow`, `TestN65_HeldPageLoadTakesNewID`, `TestN65_PageLoadHeldUntilWaitEnds`, `TestN65_AskHeldThroughWaitShowsAsLoad`, `TestN65_LongWaitEndsWithConnectionAndIdentity`, `TestN65_PageLoadSegmentGoneInWait`, `TestReadRoomRetryAfter`, `TestReadRoomLoadWaitKept` | open, interim; M2.4a1: a held page load takes a new `id`; an ask during the wait of a failed load is held until the wait ends; M2.4a2: that held ask shows in the room's view as the load, with when it is sent, rather than the failure; M2.4a3: after a page load failed, only Enter or a move onto its row asks again, never the load ahead (`TestN65_LoadAheadNeverRetriesFailedRow`, `TestAheadAfterFailure`); M3.10h: also for a room read without joining, whose wait lasts through a watch of another room and a join |
| N66 | Live delivery of a move | upstream | M2 | `TestN66_MoveIntoBufferingRoomApplies`, `TestN66_MovedIntoWaitingRoomPrints` | open, interim |
| N67 | Whether a checkpoint may advance page by page during a forward fill | upstream | M2 | `TestN67_CheckpointMovesPageByPage`, `TestResumeProperty` | open, interim |
| N68 | What `tail --resume` saves with `--room`, and for an account that is not stored | ours | M2 | `TestN68_TokenResumesAcrossRestart`, `TestN68_RoomSavesOnlyThatRoom`, `TestN68_GuestAndNameUsage`, `TestN68_TokenlessGuestSavesNothing`, `TestN68_GuestWithTokenSaves` | open, interim |
| N69 | A failed room's evicted messages print again in `tail` | ours | M2 | `TestN69_FailedRoomEvictsAboveC` | open, interim |
| N70 | `old` in the user's own `user` notification | upstream | M2 | `TestN70_SameAccountCopiesPositions`, `TestN70_OwnPositionsNotReplaced`, `TestN70_TailCopiesPositionsToNewUserID`, `TestN70_SameAccountKeepsInputHistory`, `TestN70_SameAccountCopiesSavedReads`, `TestN70_StateCopiesEntryToNewUserID`, `TestN70_FormerUserIDReadsApply`, `TestN70_ServerCursorOfFormerUserID`, `TestN70_TailNewUserIDIsLive` | observed: apron-go/11 source sends its own connections `you` without `old`, 2026-12-02 (read, not run); open; M3.8a1: a server cursor under an earlier user_id is not yours; decided by the user, 2026-12-22 |
| N71 | The removal of the user's own account | ours | M2 | `TestN71_AccountRemovedSignsOut`, `TestN71_OnlyEmptyNewRemoves`, `TestN71_TailAccountRemoved`, `TestTailerAccountRemovedHint` | open, interim |
| N72 | Does the bound of a `history` page without `room_id` bound each room? | upstream | M2 | `TestN6_ProbeFindsRooms` | open, interim |
| N73 | A reply in flight across a `server` frame or an identity change | upstream | M2 | `TestN73_HistoryAppearsDuringListing`, `TestN73_IdentityChangeDuringListing`, `TestRelistUnsupportedUntracks` | open, interim |
| N74 | Does removing an account erase what it wrote? | upstream | M2 | `TestN74_ForgetUserLeavesARowPerRun`, `TestN74_ForgetUserMembers`, `TestN74_LaterRecordsOfEveryKindIgnored`, `TestN74_RunsAsShown`, `TestN74_ManyRunsKeepOtherRows`, `TestN74_EarlierIDsNoMembersLater`, `TestN74_EarlierIDsBounded`, `TestN74_RemovedIDsBytesBounded`, `TestN74_OtherAccountRemoved`, `TestN74_RemovedAccountRows`, `TestN74_RemovedNotAmongWrote`, `TestN74_MemberAnswerRemoved` | open, interim |
| N75 | Markdown shown as written when it is long | ours | M2 | `TestN75_LongMarkdownShownAsWritten`, `TestN75_HugeTableShownAsWritten` | open, interim |
| N76 | A `body.format` other than `plain` or `markdown` | upstream | M2 | `TestN76_PaneFormatMapping` | open, interim |
| N77 | IDs that CommonMark emphasis consumes | upstream | M3 | `TestN77_IDsFollowCommonMark`, `TestN77_EmphasizedMentionNotStyled` | open, interim |
| N78 | Which form of "the server's address" is shown, and where | upstream | M2 | `TestN78_HostShownWithTitle`, `TestN78_HostCutFromTheLeft`, `TestN78_StatusBarKeepsTheHostsEnd`, `TestLoginHidesAddressQuery`, `TestSignInNotesHideAddressQuery`, `TestAddServerHidesAddressQuery`, `TestAddServerAlreadyListedNamesHost`, `TestAddServerAlreadyListedSameTitle`, `TestAddServerAlreadyListedHostForms`, `TestN78_AlreadyListedKeepsTheHost`, `TestN78_AlreadyListedEdges`, `TestN78_AlreadyListedFittedAtEachDraw`, `TestN78_AlreadyListedHostileAtEachWidth`, `TestN78_AlreadyListedChangesNothingElse`, `TestN78_AlreadyListedWidthProperty`, `TestAddServerListedNarrowGolden`, `TestN78_LabelNamesServer`, `TestLabelServers`, `FuzzLabelNames` | open, interim (as the web client, the user's call, 2026-12-03) |
| N79 | A listed server the UI cannot connect | ours | M2 | `TestN79_OneServerDoesNotStopTheUI`, `TestN79_InvalidEntryListed`, `TestN79_BadEntryShown`, `TestN79_BadEntryDoesNotHideAServer`, `TestN79_BadEntryNeverEqualsNormalized`, `TestN79_QueryOnlyFaultIsHidden`, `TestListedLinkHidesToken`, `TestN79_ListedLinksDifferingAfterHash`, `TestN79_AddServerNeverMatchesABadRow`, `TestN79_OnlyBadEntriesOpenTheUI`, `TestN79_InvalidEntryTextIsSanitized`, `TestN79_InvalidEntryGolden`, `TestServerStates`, `TestN79_TailAsksBeforeInsecure`, `TestN79_TailInsecureWithoutAsking`, `TestN79_AskedEveryRun`, `TestN79_LoginAsksBeforeInsecure`, `TestN79_NotAskedUnseen`, `TestN79_CommandsNotAskedUnseen`, `TestN79_CancelledWhileAsking`, `TestN79_NotConnectedNotice`, `TestN79_CheckAsksBeforeInsecure`, `TestN79_CheckInsecureWithoutAsking`, `TestN79_CheckSkipsInsecureGoesOn`, `TestN79_UIAsksBeforeSignIn`, `TestN79_UIAsksAtStart`, `TestN79_UIAskWaitsForOtherQuestion`, `TestN79_UIConnectAfterYes`, `TestN79_UISignInNamesNoFlag`, `TestN79_UIYesLine`, `TestN79_UIYesDials`, `TestN79_FlagLineWinsOverUIYes`, `TestN79_UIYesHoldsForRun`, `TestN79_UIPasteWhileAskingLeavesAddress`, `TestN79_UIQuestionIgnoresEarlyKeys`, `TestN79_UIQuestionCtrlCQuitsWhileSettling`, `TestN79_UINoAsksAgain`, `TestN79_AddServerInsecureAsks`, `TestN79_AddServerInsecureYesHolds`, `TestN79_AddServerAsksAgain`, `TestN79_AddServerAsksQueuedNow`, `TestN79_AddServerQuestionsSettle`, `TestN79_ProblemBeforeStateReason` | open, interim; decided for `ws://` to another machine (the user, 2026-12-03): ask every time, default no; `login`/`tail`/`check` ask; the UI asks in its status bar (M2.3d2); `/add-server` asks for a new address, and again for a server refused by a no (M2.3f). A bad entry shows `#…` for what follows a `#` (decided, the user, 2026-12-28) |
| N80 | A thread whose parent is not joined, is a thread, is not a valid id, or is the room itself | upstream | M2 | `TestN80_RoomsListedCarryParentAndPrivate`, `TestN80_ThreadWithoutJoinedParentIsARoom`, `TestN80_ThreadMentionsUseDirectParentOnly`, `TestN80_NewThreadParent`, `TestSwitchThreadsAsk`, `TestSwitchThreadsName`, `TestN80_LearnedThreadWithoutItsRoom`, `TestLabelRoomNames` | open, interim; the switcher asks for the threads of the room a new thread would go under, and names a thread whose room is not joined by its own name alone (M3.7a3), as the `o` view and a room it opens do (M3.10d, M3.10j1) and the short label of an Apron link (M3.10f); a public thread counts its direct parent's members for a mention, not a grandparent's, and a parent the client does not hold counts no one, M3.3a1, 2026-12-19 (the user's OK) |
| N81 | An identity change on a server without `rooms` | ours | M2 | — (nothing to list the new identity's rooms) | open, interim |
| N82 | A room title that starts with `#` | observe | M2 | `TestN82_TitleWithHashNotDoubled` | open, interim; observe on apron-go/11 and the demo |
| N83 | Your reactions and messages under an earlier `user_id` of your account | upstream | M2 | `TestN83_OwnReactionsByNewestUserID` | open, interim |
| N84 | What the pane shows between a change to another account and its listing | ours | M2 | `TestN84_NoRowsUntilListed`, `TestN84_SameAccountKeepsRows`, `TestN84_UnsupportedListingShowsRows`, `TestSignInOtherUserDropsPanes`, `TestN84_LeaveSentUntilListed`, `TestN84_RefusedRelistingLearnsFromMessages`, `TestN84_RefusedRelistingTracksNoJoined`, `TestN84_QuotesWaitForTheListing`, `TestN84_QuotesWithoutRooms` | open, interim; after a refused re-listing the sidebar is unlisted, untracked and learns rooms from messages, as N62's first connection; a UI sign-in as another user drops the old user's panes (2026-12-09) |
| N85 | The name of an untitled private room: `room_id` (spec) or its people (web client) | upstream | M2 | `TestN85_PeopleOfUntitledPrivateRoom`, `TestN85_MembersFollowMemberships`, `TestN85_NamesFollowUsers`, `TestN85_KnownTruncatedCleared`, `TestN85_RejoinAndYourName`, `TestN85_UntitledPrivateRoomNamedByPeople`, `TestN85_JoinerNameForEveryUser`, `TestN85_NullNameClears` | open, interim; clarification needed, the user raises it; the normative fixture `membership.json` step 27 expects no kept user for a live joiner, against the joiner's name this interim keeps: N150 |
| N86 | Which users count for `Name (@user_id)` | upstream | M2 | `TestN86_PeopleToldApartAcrossRooms`, `TestN86_YourNewName`, `TestN86_PaneAuthorsToldApart`, `TestN86_AuthorsFollowRenames`, `TestN86_KeptNamesToldApart`, `TestN86_YouCountUnderKeptName`, `TestN86_ViewReactorsToldApart`, `TestN86_OutboxRowsUnderKeptName`, `TestOutboxRowsToldApartFromTwin`, `TestN86_GoneRoomRowNamedByItsPane`, `TestN86_InviteNamesToldApart`, `TestN87_QuotedAuthorChangesIDLater`, `TestN87_QuotedYouChangeIDLater`, `TestN94_QuotedAuthorsIDTakenLater`, `TestN86_AuthorNamedAsAnotherID`, `TestN86_AuthorNamedAsYourID`, `TestN86_ViewNameIsAnotherID`, `TestN86_ViewOwnIDName`, `TestN86_MentionNameIsAnotherID`, `TestN86_MentionRedrawnWhenIDOwnerAppears`, `TestN86_InviteNameIsAnotherID`, `TestN86_PeopleNamedAsAnotherID`, `TestN86_TypistNamedAsAnAuthorsID`, `TestN86_AuthorNamedAsAQuotedID`, `TestN86_OwnIDNotRepeatedInRoomName`, `TestN86_LookAlikeIDsInRoomNames`, `TestN86_LongNameKeepsID`, `TestN86_NameAndIDShareCells`, `TestN86_LongNameKeepsIDInRoomName`, `TestN86_InviteLongNameKeepsID`, `TestN86_SwitcherFindsLongNameWithID`, `TestN86_PaddedNameKeepsID`, `TestN86_PaddedNameInRoomName`, `TestN86_InvitePaddedNameKeepsID`, `TestPeopleIndexSenderHasTheName`, `TestN86_MentionNameIsASenders`, `TestN86_InviteNameIsASenders`, `TestN86_EarlierIDIsOnePerson`, `TestN86_ViewEarlierIDIsOnePerson`, `TestN86_QuotedAuthorsToldApart`, `TestN86_QuotedAuthorUnderTwoNames`, `TestN86_QuotedAuthorPastTheBound`, `TestN86_QuoteHeadParts`, `TestN86_NameWithAQuoteMark`, `TestN86_NameThatHoldsAnID`, `TestN86_NarrowHeaderKeepsID`, `TestN86_MessageMenuTitleKeepsID`, `TestN86_SenderNamedOnlyInMessages`, `TestN86_SenderRenamedInMessages`, `TestN86_NewestRecordedName`, `TestN86_KeptNameBeforeRecorded`, `TestN86_MemberNameBeforeRecorded`, `TestN86_RecordedNameInTheIndex`, `TestN86_RecordedNameCut`, `TestN86_RecordedNameRebuilds`, `TestN86_RecordedNameRebuildsAcrossRooms`, `TestN86_PersonsRecordedNameRebuildsNothing`, `TestN86_MovedMessageNewName`, `TestN86_CutThreadSenderKnownFromTheParent`, `TestN86_EmbeddedReplyNames`, `TestN86_StoreSenderName`, `TestN86_StoreSenderNameNotAString`, `TestN86_StoreSenderNameOlderSnapshot`, `TestN86_SenderNameBytes`, `TestN86_LongSenderNamesTrim`, `TestN86_SenderMessageNameToldApart`, `TestN86_PopupFindsSenderByRecordedName`, `TestN86_RecordedNameHostile`, `TestN86_BannerSharedNameKeepsID` | open, interim; a banner names its sender by the same rule (M4.5a, B14; the user, 2027-01-01); a sender with no kept name counts by the newest recorded one (fix `fix/sender-name-not-counted`); senders count, and one account's two IDs are one person (fix `fix/shared-names-count`); a name that is another's user_id is told apart, and a long name is cut, not the ID after it (fix `fix/name-is-another-id`); authors from the kept user object (M2.4f1); reactors in the view overlay (M2.4f2); your outbox rows as the pane names you, a gone room's row by the pane it is drawn in (decided by the user, 2026-12-18) |
| N87 | Another user's new `user_id` or removed account, and member lists | upstream | M2 | `TestN85_NamesFollowUsers` (rename), `TestN87_NewUserIDAndRemovedAccount`, `TestN87_RenameAfterNewUserID`, `TestN87_NewUserIDWithoutName`, `TestN87_YourNewUserID`, `TestN87_NewUserIDLinkedBeforeNamed`, `TestN87_PeopleIndexUnderNewestUserID`, `TestN87_RoomViewNewest`, `TestN87_NewestOfQuotes`, `TestN87_MentionBesideAnEarlierID`, `TestN87_LinkRedrawsThePane`, `TestN87_QuotedEarlierID`, `TestN87_ViewReactedUnderBothIDs`, `TestN87_ReactorLinkRedrawsAMention`, `TestN87_QuotedAuthorNewestID`, `TestN87_QuotedAuthorChangesIDLater`, `TestN87_QuotedYouChangeIDLater`, `TestN87_QuoteAuthorsToldAtOnceAndAfterChanges`, `TestN87_QuoteAuthorsNewestByFrame`, `TestN87_QuoteAuthorsOverASignIn`, `TestN87_QuoteAuthorsNotTold`, `TestN87_QuoteAuthorsChangeAndReverse`, `TestN87_QuoteAuthorsNamedAnew`, `TestN87_QuoteAuthorsWork`, `TestN87_QuoteAuthorsIdle`, `TestN87_QuoteAuthorsReplacedInRelay`, `TestN87_QuotedAuthorNothingToTellApart`, `TestN87_QuotedAuthorNotLinked`, `TestN87_QuotedAuthorsForgotten`, `TestN87_QuotedAuthorOfAnotherServer`, `TestN87_QuotedAuthorInTwoPanes`, `TestN87_QuotedAuthorOrders`, `TestN87_QuotedAuthorNothingChanged`, `TestN87_QuotedAuthorNewerIDBytes`, `TestN87_QuotedAuthorHostileNewerID`, `TestN87_MemberListOneEntry`, `TestN87_MemberAnswerIDs`, `TestN87_NotifySenderNewestID` | open, interim; `RoomView.Newest` gives the pane the links for the users its rows show (fix `fix/shared-names-count`), and `Quotes.Newest` for the authors it quoted (fix `fix/quoted-id-change`); a banner's sender is under the newest ID (M4.5a) |
| N88 | Is a `~` `user_id` a system identity a client may trust for styling? | upstream | M2 | `TestN88_SystemIdentityHeaderByID` | open, interim |
| N89 | A transient notice for a room not listed, or with no room before any is listed | ours | M2 | `TestN89_RoomlessNoticeLogged`, `TestN89_WelcomeReplacedInLog`, `TestN89_WelcomeBarFirstConnection`, `TestN17_NoticePlacement` | open, interim |
| N90 | What may be removed from a reaction key before display | ours | M2 | `TestN90_ReactionKeyKeepsJoiners` | open, interim |
| N91 | When a thread is opened, and which H its first recovery takes | upstream | M2 | `TestN91_OpenThreadHeadIncludesLiveRecords`, `TestN91_OpenThreadAfterTrim`, `TestN91_OpenedThreadSentTracked`, `TestN91_OpenedUntilLeftOrAccountChange`, `TestN91_CursorPassingThreadDoesNotOpenIt` | open, interim |
| N92 | What bounds a room while its pane is scrolled back | ours | M2 | `TestN92_ScrolledBackCountBound`, `TestN92_ScrolledBackByteBound`, `TestN92_TrimmedDirectRoomSaysNotKept`, `TestN92_MiddleTrimCount`, `TestN92_MiddleTrimBytes`, `TestN92_MiddleTrimKeepsViewPart`, `TestN92_MiddleTrimKeepsI1`, `TestN92_MiddleTrimSegmentCap`, `TestN92_MiddleTrimWaitsForLoad`, `TestN92_FailedRoomKeepsInterim`, `TestN92_MiddleTrimThroughSession`, `TestN92_MiddleTrimWaitsForPageLoad`, `TestN92_PaneStaysAfterMiddleTrim` | open, interim; target built (M2.4c): on a server with `history` a covered room loses its middle, the view kept; the interim rule stays for direct and failed rooms and a server without `history` |
| N93 | Where a server error without a request is shown | ours | M2 | `TestN93_ServerErrorsReported`, `TestN93_ServerErrorLogged`, `TestN93_ErrorNotInNoticeSlot`, `TestN93_ServerErrorShown`, `TestN93_KeptErrorGoesWithItsConnection`, `TestN93_StateReasonBeforeServerError`, `TestN93_SignedOutBeforeServerError` | open, interim |
| N94 | A removed account's user_id given to a new account | upstream | M2 | `TestN94_RemovedUserIDReused`, `TestN94_EarlierUserIDReused`, `TestN94_ReusedUserIDKeepsItsName`, `TestN94_ReusedIDTakesTheNameOfOld`, `TestN94_ReusedIDTakesNoRecordedName`, `TestN94_TakenOverIDTakesNoRecordedName`, `TestN94_SignedInIDTakesNoRecordedName`, `TestN94_TakenOverIDTakesNoMembershipName`, `TestN94_TakenOverMarkStays`, `TestN94_NextHolderTakesNoRecordedName`, `TestN94_TakeoverSeenAtTheNextIDChange`, `TestN94_TakenOverMarksBound`, `TestN94_NewestAfterAReusedOrTakenBackID`, `TestN94_ReusedIDTakesItsOwnLinks`, `TestN94_YouTakeAReusedID`, `TestN94_SignedInUnderAReusedID`, `TestN94_JoinerNewerThanHeld`, `TestN94_MembershipNewer`, `TestN94_QuotedAuthorsIDTakenLater`, `TestN94_RemovedAccountHistoryDropped`, `TestTypingIgnored`, `TestTypingForgotten` | open, interim; an ID taken over with no kept name counts by the ID alone in the people index, and a name kept from before counts until a user object replaces it (decided by the user, 2026-12-27); accepted gap: a new account that only posts under an ID another one changed from stays linked to it (design §9.10) |
| N95 | What a retry shows when the history cannot be retried now | ours | M2 | `TestN95_RetryNotStuck`, `TestN95_RetryFailingAgainIsReported`, `TestRetryQueueFullLeavesRowRetryable`, `TestRetryFailureRowAfterSessionEnds`, `TestN95_RetryAfterSessionEnds` | open, interim |
| N96 | Where the read cursor starts without a server cursor (the saved one starts it, 2026-12-12) | ours | M2 | `TestN96_ReadStartsAfterFirstRecovery`, `TestN96_DirectRoomCountsFromZero`, `TestN96_ThreadOpenedKeepsLiveUnread`, `TestN96_FailedThenRetryCountsAsRead`, `TestN96_AppliedWithRecoveryCountsAsRead`, `TestN96_RoomJoinedWhileRunningCountsAll`, `TestN96_RoomJoinedWhileDisconnectedCountsAll`, `TestN96_NewAccountListingIsAStart`, `TestN96_HistoryGainedIsNotAJoin`, `TestN96_JoinedAgainIsNotAJoin`, `TestN96_JoinedRoomRestartedStaysJoined`, `TestN96_LeftUntrackedRoomForgetsR`, `TestN96_JoinedRoomReadThenRestartedIsRead`, `TestN96_SavedReadPlacesDividerAndMark`, `TestN96_SavedReadStartsCount`, `TestN96_SavedStartRaisedToOwnMessage`, `TestN96_SavedReadThreadOpened`, `TestN96_SavedReadWasDirect`, `TestN96_SavedReadFailedRecovery`, `TestN96_SavedReadFailedThenRetryRingsNothing`, `TestN96_SavedReadNeverBelowThisProcessReads`, `TestN96_SavedReadNotForJoinOrReconnect`, `TestN96_SavedReadRestartAndAccountChange`, `TestN96_UISessionGetsSavedReads`, `TestReadLogSavedCursor`, `TestSavedReadsOfAnotherUserIDNotTaken`, `TestSessionSavesReads`, `TestSessionSavesReadAtEnd`, `TestFillForUnread`, `TestFillStopsAtGap`, `TestN96_DirectRoomEditOfOlderMessageIsRead`, `TestN96_DirectStartMovedOlderMessageIsRead`, `TestN96_ThreadMadeWhileRunningMovedInIsRead`, `TestN96_WatermarkIsFixedWhenTaken`, `TestN96_WatermarkWithoutLatestStartsAtZero`, `TestN96_MovedInAboveWatermarkCounts`, `TestN96_WatermarkForgottenOnLeave`, `TestN96_WatermarkForgottenOnRestart`, `TestN96_WatermarkAfterAccountChange`, `TestN96_WatermarkDroppedWithEvictedRoom`, `TestN96_JoinedThreadWatermarkFromRecord`, `TestN96_DroppedRoomKeptAgainReadsAsFirstListed`, `TestN96_RelistedRoomReadsAsFirstListed`, `TestN96_ReadRoomReadCursorStartsAtPosition`, `TestN96_ReadRoomWithNothingLoadedAtJoin`, `TestN96_ReadRoomOtherLogAtJoinDuringWait`, `TestN96_ReadRoomCursorAfterRestartedLog`, `TestN96_ReadRoomLiveBeforeRecovery`, `TestReadRoomHeldCountsWithoutRooms`, and N127's tests, `TestServerCursorStartsCount`, `TestServerCursorStates`, `TestServerCursorEndsJoin`, `TestServerCursorRingsAfterFailedRecovery` | open, interim; as the web client; revisit after feedback; M3.8a1: the server's cursor, when one came, starts the count too, the later of the two; M3.10h: a room read without joining starts at its position |
| N97 | When the room in view counts as read: some of its newest message's own text on screen, more than its author line and the line it quotes | ours | M2 | `TestN97_ReadOnlyWhenNewestDrawn`, `TestN97_AuthorLineAloneNotRead`, `TestN97_OneRowPaneAuthorLineCounts` | open, interim; as the web client, but its author line and a reply's quoted line alone do not count, except in a pane of one row (user, 2026-12-30, fix-space-skips-tall-lines); revisit after feedback; M2.4b: held back at rows not loaded (N120), and marked read on purpose by `/read` and the menu's `Mark read past them` |
| N98 | What a room shows when its count is a lower bound and nothing held is unread | ours | M2 | `TestN98_LowerWithNothingUnreadHasNoMark` | open, interim; revisit with the failed mark (M2.4) |
| N99 | A mention added by an edit to a message at or below `R` | upstream | M2 | `TestN99_MentionAddedBelowRNotCounted`, `TestN99_EditMentionBelowRRingsAndIsUnread`, `TestN99_EditedMentionOpensAndReads`, `TestN99_EditedMentionClearsOnlyWhenDrawn`, `TestN99_EditedMentionsGoWithUserID`, `TestN99_EditedMentionCountsAsMentionOnly`, `TestN99_SwitchInSelectionSelectsEditedMention`, `TestN99_SwitchLateSelectsEditedMention`, `TestN99_LateSelectionEndsWithOnlyEditedMention`, `TestN99_SwitchInInputPlacesEditedMention`, `TestN99_ReadKeepsEditedMentionCount`, `TestN99_EditedMentionInDirectRoomSurvivesOpening`, `TestN99_EditedMentionAboveSavedCursorCountsOnce`, `TestN99_EditedMentionOfMessageNotHeldInDirectRoom`, `TestN99_EditedMentionAsFirstChangeOfDirectRoom`, `TestN99_EditedMentionSurvivesSettleJoined`, `TestN99_EditMentionStartsDirectRoomOnlyWhenLive`, `TestServerCursorEditedMention`, `TestN99_EditedReadOfOldLogDropped`, `TestN99_EditedReadOfOldAccountDropped`, `TestN99_EditedMentionWaitsForTheViewOfTheUnreadsEpoch`, `TestN99_EditedMentionDrawnIsReadByTheSession`, `TestN99_EditedMentionAuthorLineAloneNotRead`, `TestN208_EditBannerNamesTheAuthor` | open, interim; clarification needed; rings and counts as unread until drawn (user, M2.2f2); a mention only in the status record (M2.2f4); a room opened in selection mode selects it (M2.4h), and one opened from the input places it in view once a view brings it (fix-ctrl-k-reads-at-once); M2.4b: `/read` and `Mark read past them` clear edited mentions without drawing (`TestMarkReadRoom`); M3.8a1: the server's cursor leaves edited mentions until drawn; M3.11a: the window title counts it the same (`TestTitleUnreadIsRecordSum`); M4.5a: such an edit sends a banner while you are away |
| N100 | What a history load rings for | ours | M2 | `TestN100_MissedRingsOnce`, `TestN100_MissedCountsEachMessage`, `TestN100_MissedPrivateRings`, `TestN100_JoinedRoomRingsOnce`, `TestN100_MissedNotStaleAfterUntrack`, `TestN100_MissedReplyCounted`, `TestN100_JoinedWhileDisconnectedIsAFirstLoad` | open, interim; the user's decision (M2.2f2); the status record counts recovered replies (M2.2f4); a banner has counts, as `2 mentions, 5 private messages while disconnected`, without the end for a join's first load (M4.5c, B3, B4) |
| N101 | What the saved read cursor is keyed by, and how long it lives | ours | M2 | `TestN101_RestartForgetsSavedRead`, `TestN101_SavedReadAboveRNotLowered`, `TestSavedReadsKeptAcrossReconnect`, `TestSessionSavesMarkedRooms`, `TestSessionSavesNothingForNewGuest`, `TestStateSecondProcessKeepsReadsInMemory`, `TestN101_NoWriteKeepsThisRunsReads`, `TestSessionReadOfAnotherAccountNotSaved` | open, interim; the session saves it since D-M1, 2026-12-16; looked at again with M3 built, 2026-12-28: kept |
| N102 | When the mutes sent after a sign-in are all in | upstream | M2 | `TestN102_MutesKeptOverSignIn`, `TestPrefsServerKnown`, `TestN102_StatusDroppedBeforeLive`, `TestN102_StatusFrameAgainBeforeLive`, `TestStatusMuteLimitAtSignIn`, `TestN102_QuietToldAtNewSignIn`, `TestQuietForgottenAtNewSignIn`, `TestStatusForgottenAtNewSignIn`, `TestRecordCountsAfterNewSignIn`, `TestPrefsNotKnownAfterNewSignIn`, `TestQuietKeptWithoutNewSession` | open, interim; clarification needed; Preferences say "not known" until Live (M2.2h1); a new session after a sign-in from the UI starts with nothing silenced and the status not known; M3.11a: the window title counts the same, so a number may show for a moment at a start or sign-in (`TestTitleUnreadIsRecordSum`) |
| N103 | Whether a timed mute ends by the client's clock | upstream | M2 | `TestN103_TimedMuteEndsLocally`, `TestStatusMuteLimitLineAfterDrop` | open, interim; clarification needed; observed: aprond (`3b08304`, apron-go/11) echoes the seconds asked and sends `mute: false` at the end, 2026-12-06; observe the demo; M3.11a: the window title counts the same (`TestTitleUnreadIsRecordSum`, `TestTitleUnreadMutes`) |
| N104 | A mute on a thread, and what a muted room's threads show | upstream | M2 | `TestN104_ThreadsOfMutedRoomNotListed`, `TestN104_ThreadOwnMuteApartFromRoom`, `TestN104_UnmuteLineUnmutesTheRoom` | open, interim; clarification needed |
| N105 | The `Content-Type` of an upload's `PUT` | upstream | M4 | `TestN105_ContentType`, `TestN105_UploadLimitsUnknownType`, `TestN105_UploadRefusedByLimits`, `TestAttachSends`, `TestHEICHead`, `TestUploadHEIC`, `TestHEICAsItIs` | open, interim (M4.2a1: the types, and a file of no known type refused only by `*/*` or an empty `upload`); clarification needed; answered in part by `ext:media`, 2026-12-28; observed: aprond (`3b08304`, source) uses the header and sniffs without it, 2026-12-06; observe on the demo and apron-go/11; an attached file goes with the same types (M4.2b1); `heif` added, and a converted HEIC goes as `image/jpeg` (M4.2b4) |
| N106 | An upload limit learned only after the message is published | upstream | M4 | `TestN106_UploadLimits`, `TestN106_UploadLimitsMalformed`, `TestN106_LimitsBeforeTheWrite`, `TestN106_UploadWriteFails`, `TestN106_EmptiedMessageDeleted`, `TestN106_AttachedLimitsAtEnter`, `TestN106_SeveralLimitsAtEnter`, `TestIntegrationSeveralFiles`, `TestN106_RefusedFileNamed` | open, interim (the limits are read, malformed ones set none, M4.2a1; looked at again before each write of a message with a file, except one sent again with an unanswered `id`, M4.2a2; a message left with no text and no file is deleted, M4.2a8; a try posts a new message, M4.2a9, `TestN108_TryAgainIsNewMessage`); clarification needed; answered in part by `ext:media` (`upload`), 2026-12-28; observed: aprond (`3b08304`, source) answers 413 `This upload is limited to N bytes` and republishes an emptied message without tombstoning it, 2026-12-06; observe the demo; an attached file is held to the limits when it is attached, at `Enter` and at the `y` of the join's question, M4.2b1, 2026-12-30; so is each of several, also at the `y` of the question before a send, the first one over them named, M4.2b5, 2027-01-01; asks also for a total per message among the announced limits: aprond (`b9ca7aa`, source) holds 20 MB a message and announces nothing, 2026-12-31 (M4.2b2) |
| N107 | Whether coming back from the editor counts as attention | ours | M2 | `TestN107_EditorReturnIsInputButReadsNothing`, `TestN107_EditorReturnSendsNoCursor`, `TestN107_EditorReturnAndIdle`, `TestN107_DraftEditorReadsNothing`, `TestBannerHandover` | closed; decided by the user, 2026-12-22 (M3.8a2, B15; M3.9a, B5): the return reads nothing and sends no cursor; no new idle report while the terminal is handed over; M4.5a, B9: it counts as input for the banner too |
| N108 | Does a save that adds an `upload` get `write_url`? | observe | M4 | `TestN108_TryAgainIsNewMessage`, `TestAttachTryAgain`, `TestSeveralTryAgainLines` | open, interim; no save that adds an `upload` is sent: a failed upload is tried again as a new message (the user, 2026-12-29; built, M4.2a9); observed: aprond (`3b08304`, source) yes, 2026-12-06; observe on the demo and apron-go/11; the same for a message with an attached file, M4.2b1, 2026-12-30, and for each file of a message with several, from its own path, M4.2b5, 2027-01-01 |
| N109 | When a write has failed, and when its last snapshot comes | upstream | M4 | `TestN109_CancelSendsNothing`, `TestN109_LaterSnapshotTakesFailureBack`, `TestN109_CancelAgainstAprond`, `TestN109_SeveralFilesStartWithinAMinute` | open, interim; a cancel ends the request, and no row waits for the snapshot (M4.2a3); a later snapshot takes the row away or empties the message (M4.2a8); clarification needed; observed: aprond (`b9ca7aa`) publishes the message without the file at once after a `PUT` cancelled in the middle, 2026-12-30; observe the demo; several files are written in turn, all that wait after a minute (M4.2b2) |
| N110 | A `status` request's `{}` without the `status` notification | upstream | M2 | `TestN110_ResultWithoutStatusChangesNothing` (client and UI), `TestN110_AnotherAccountReplyNotEchoed` | open, interim; clarification needed; observed: aprond (`3b08304`, apron-go/11) sends the `status` before the `{}`, also for a request that repeats the mute, 2026-12-06; observe the demo |
| N111 | Values in `server.status` beyond `dnd` and `invisible` | upstream | M2 | `TestN111_OnlyKnownOptionalValuesOffered` (client and UI) | open, interim; clarification needed; observed: aprond (`3b08304`) lists `dnd` and `invisible`, and takes each of the four in `me` (the M2.2h5 hand check, 2026-12-06); benchchat, a benchmark server in the same repository, lists `online` and `away`, 2026-12-06; observe the demo |
| N112 | A `you` without `status`, or with `null`, in `me`'s result | upstream | M2 | `TestN112_MeResultWithoutStatusKeeps`, `TestN112_SignInWithoutStatusNotKnown` | open, interim; clarification needed; observed: aprond (`3b08304`) carries `status` in each `me` result, 2026-12-06; observe the demo |
| N113 | `retry_after` in reply to a write: was it executed, is its `id` remembered, does the wait outlast the connection | upstream | M2 | `TestN113_RetryAfterWaitsAndResendsSameID`, `TestN113_RetryAfterClampedAndIdentity`, `TestN113_RateLimitedNotMaybeForOtherUser`, `TestN113_WaitHoldsAcrossIdentityChange`, `TestN113_RetryAsNewUserDropsLateWait`, `TestN113_ThirdRetryAfterLateFails`, `TestN113_LateRetryAfterThenHolds`, `TestN113_RateLimitedRow`, `TestN113_RetryAfterWithAnOpenWriteMayHaveRun`, `TestN113_RetryAfterUnderReplacedID`, `TestN113_MarkedByRetryAfterWords`, `TestN113_WriteJoinKeepsItsID`, `TestN113_WriteJoinNewIDAfterTheThirdWait`, `TestN141_IntentResentUnchangedAfterWait`, `TestN113_ThirdRetryAfterEndsAction` | open, interim; the `room_join` a post or a reaction waits for keeps its `id` too (M3.10k1); one that comes while an earlier write of the entry has no answer marks it as one that may have run (fix-late-command-answer, 2026-12-23); which write an answer is for is taken as the newest (N198); a write that sets state goes again after the wait with the same `id` and params, checked first (N141); one that comes after a `user_id` change holds as one before it (fix-rename-lost-reply-words, 2026-12-23); clarification needed; found in the M2.3 slice review, 2026-12-08; the row's text decided in M2.3b1; observe: whether aprond answers a rejected post's `id` sent again (still open); M2.3b2: the row counts the wait down and holds its room's queue, and a post failed by its third `retry_after` stays, keeps the wait, and offers `R in 1m 20s` (M2.3a's note and its gap are gone); observed: aprond (`3b08304`, `--messages-per-minute 1`) answers a post over its limit with `retry_after`, and the row and the post held behind it show (`handcheck/m2.3b2.hc`), 2026-12-09; an action a third `retry_after` fails ends, with a box, and an edit so failed holds nothing (fix-refused-actions-end) |
| N114 | Deduplication across a `user_id` change of the same account | upstream | M2 | `TestN114_SameAccountRenameFailsEntries`, `TestN114_OtherUserMayBePosted`, `TestN114_RefusedThenQueuedNotMaybe`, `TestN114_OtherUserWrittenMayHaveBeenSent`, `TestLeaveQuestionKeepsItsAccount`, `TestN114_RefusedInFlightStaysFailedAcrossIdentityRoundTrip`, `TestN114_RefusedWriteInFlightEndsAcrossIdentityChange`, `TestN114_CommandErrorOtherUserFlag`, `TestRoomChangeFailed`, `TestCreateEndTexts`, `TestThreadEndTexts`, `TestInviteRemoveFailed`, `TestRetryForAnotherUserSendsNothing`, `TestN114_InvalidReplyInFlightIsAnotherUsers`, `TestN114_ActionNeverWrittenEnds`, `TestN114_ActionWaitingEnds` | open, interim; found in the M2.3b1 spec review, 2026-12-08; a post refused after the change is taken as refused for the user it was written as, failed again with that refusal when that user is back (fix/failed-post-resent, 2026-12-20), but a `retry_after` then is a wait (N113); M2.3b2's row says `your account's user id changed`, and `may not have been sent` for a post written under the old `user_id`, with `R send as @<user>`; the `/leave` question's `y` under another `user_id` sends nothing: `nothing sent: you are signed in as another account now`, M3.1d2, 2026-12-18, the text agreed by the user, 2026-12-18; a `/create`, `/thread`, `/invite`, `/remove`, `/rename` or `/topic` written under the old `user_id` says `it may have <did> already` first, but not one whose writes were each answered `retry_after` (N113; fix-rename-lost-reply-words, 2026-12-23); a retry pressed while the screen did not show the new `user_id`, or any one of the failed entries as made under another, sends none of them where one was made under another than the one signed in, or shown as one: `not sent: you are signed in as another account now`; a write in flight whose answer can't be read fails as the other user's, M4.1e4, 2026-12-29; a move, deletion or reaction that did not run ends at the change (fix-refused-actions-end) |
| N115 | The result of a deduplicated `message` post, and a post that never shows | upstream | M2 | `TestN115_ConfirmedCarriesMessageID`, `TestN115_SentRowUntilMessage`, `TestPostJoinsFirst`, `TestChangeJoinsFirst`, `TestThreadJoinsFirst`, `TestLeftChangeGoesWithoutAJoin`, `TestJoinChangeLeftElsewhere` | open, interim; clarification needed; found in the M2.3b1 spec review, 2026-12-08; observed: aprond (`3b08304`) answers a deduplicated resend with the original `message_id` (`TestIntegrationOutbox`), 2026-12-08; whether it broadcasts again not observed; observe the demo; M2.3b2: a confirmed post whose message the store lacked (`Confirmed.Held`) stays as `sent · it shows here when the room reloads` until the message is in the room's view |
| N116 | Client-side commands and the server's, in one `/` namespace | upstream | M2 | `TestN116_SetReturnAndAddServerAreLocal`, `TestN116_CompletedPathStaysLocal`, `TestN116_ReadIsLocal`, `TestN116_ReconnectIsLocal`, `TestN116_RefreshIsLocal`, `TestN116_MouseIsLocal`, `TestCommandLineBreakRefused`, `TestN116_OtherSetGoesToServer`, `TestCommandHelpWithoutSessionOrFrame`, `TestStatusLinesWithoutStatus`, `TestN116_StartOfLocalNameCompletes`, `TestN116_LeaveIsLocal`, `TestLeaveTakesNothing`, `TestN116_JoinIsLocal`, `TestN116_CreateIsLocal`, `TestN116_RenameTopicLocal`, `TestN116_InviteRemoveLocal`, `TestN116_InviteTypedInFull`, `TestN116_ThreadIsLocal`, `TestN116_LogIsLocal`, `TestN116_PrefsIsLocal`, `TestN116_StartOfNoWordsCommandRuns`, `TestN116_UploadIsLocal`, `TestN116_MembersIsLocal`, `TestN116_PathIsNotACommand`, `TestN116_PathIsNotACommandByAnyRoute`, `TestN116_PathLineStaysOneWithCursorInside`, `TestSeveralOverPathLine`, `TestN116_NotifyIsLocal` | open, interim; clarification needed; found in M2.3a, 2026-12-08; interim answer widened to `/add-server` in M2.3f, 2026-12-09, to `/read`, `/read all` in M2.4b, 2026-12-11, to `/reconnect` in M2.4d, 2026-12-12, and to `/mouse` in M2.4g, 2026-12-14; to `/members` in M4.4a3, on a server without `rooms` too, 2027-01-01; a local command with a line break inside refused, M3.1b1, 2026-12-16; `/keys`, `/quit` and, without `command` (or a session, or a `server` frame yet), `/help` local, every other `/set` line and every other first word sent as a `command`, `/upload` and `/notify` kept back until M4, M3.1b2, 2026-12-16; commands from an `actions` embed never run a client-side one (M2.3f, 2026-12-10); a link's `server=` asks before it adds a server (A.4), 2026-12-24, no link's is added yet; observed: aprond (`3b08304`) takes a `message` that starts with `/` as a message, and a line break as `\n` (`handcheck/m2.3a.hc`), 2026-12-08; aprond answers `/kick @bob` without `body.mentions` with its usage, M3.1b2, 2026-12-16; `/nick`, and `/status`, `/mute`, `/unmute` unless the frame lacks `status` and the server has commands, run in the client as the requests they match (§4.1's own case, no departure), M3.1b3, 2026-12-16 (`TestStatusLinesWithoutStatus`); a line that is a strict start of a local command's name (`/set`, `/re`) completes on Enter and sends nothing, the server's command of that name reached by `Esc`, then Enter, or with more words, M3.1c1, 2026-12-17 (`TestN116_StartOfLocalNameCompletes`); the same for a strict start of a listed server command's name (`/emb` puts `/embed-terminal `; the name in full sends it), M3.1c4, 2026-12-17 (`TestN116_StartOfServerNameCompletes`); `/leave` local as `room_leave` where the frame has `rooms` or is not known yet (§4.1's own case), and `/leave` with words after it refused, never sent (a departure: a server's `/leave <words>` cannot be reached while the frame has `rooms`), M3.1d2, 2026-12-18 (`TestN116_LeaveIsLocal`, `TestLeaveTakesNothing`); `/join <name>` local as `room_join` where the frame has `rooms` or is not known yet (§4.1's own case, no departure), M3.1d3, 2026-12-18 (`TestN116_JoinIsLocal`); `/create <title>` and `/create-private <title>` local as `room_set` creating a room where the frame has `rooms` or is not known yet (§4.1's own case, no departure), M3.2a2, 2026-12-18 (`TestN116_CreateIsLocal`); `/rename <title>` and `/topic [text]` local as `room_set` changing the room in view where the frame has `rooms` or is not known yet (§4.1's own case, no departure), M3.2a3, 2026-12-19 (`TestN116_RenameTopicLocal`); `/invite @user` and `/remove @user` local as `room_join` and `room_leave` with a `user_id` where the frame has `rooms` or is not known yet (§4.1's own case, no departure), and `/invite` in full then Enter runs the local command where the server lists a longer name that starts with it (aprond's `/invite-device`), M3.2a4, 2026-12-19 (`TestN116_InviteRemoveLocal`, `TestN116_InviteTypedInFull`); observed: aprond's `/kick @carol` with `body.mentions` removes her, M3.3a1, 2026-12-19 (`handcheck/m3.3a1.hc`); `/read` sends `activity` since M3.8a2 and stays a local command (decided by the user, 2026-12-22, B15); `/prefs` local and never sent (a departure: a server's own `/prefs` cannot be reached; aprond (`3b08304`) has none), M4.1a1, 2026-12-28 (`TestN116_PrefsIsLocal`); Enter on a strict start whose chosen row is a command that takes no words (`/keys`, `/help`, `/prefs`, `/log`, `/mouse`, `/reconnect`, `/unmute`, `/read`, `/read all`) runs it at once instead of completing it, also where `/help` or `/unmute` is the server's own command (that `/unmute`: planner, 2026-12-29), M4.1a2, 2026-12-29 (`TestN116_StartOfNoWordsCommandRuns`); `/refresh` local and never sent (a departure: a server's own `/refresh` cannot be reached), and Enter on a start of its name (`/ref`) runs it at once, sending `history`, M4.1e1, 2026-12-29 (`TestN116_RefreshIsLocal`, `TestN116_StartOfNoWordsCommandRuns`); `/upload` local in every state and never sent (a departure: a server's own `/upload` cannot be reached, and `//upload` sends a message), since a local path must not reach the server, M4.2a4, 2026-12-29 (`TestN116_UploadIsLocal`); a line that starts with one `/` and has another `/` in its first word (a space after a `\` does not end it), as a pasted path left in the text, is refused and stays (a departure: §4.1 has it sent as a `command`, so a server command whose name has a `/` can't be run from the input), for `/upload`'s reason; `/photo.png` and `/My Files/a.png` (a plain space) are still sent (decided by the user, 2026-12-30), M4.2b1 (`TestN116_PathIsNotACommand`, `TestN116_PathIsNotACommandByAnyRoute`); over such a refused line files attach as over any text, and a path put into it stands apart as a word of its own (decided by the user, 2027-01-01), M4.2b5 (`TestSeveralOverPathLine`); `/notify` local and never sent (no longer kept back; a departure: a server's own `/notify` cannot be reached; aprond (`3b08304`) has none), M4.5b, 2027-01-01 (`TestN116_NotifyIsLocal`) |
| N117 | A confirmed post to no room, or to a room gone since | upstream | M2 | `TestN117_NoSentRowWithoutRoom` | open, interim; clarification needed; found in the M2.3b2 spec review, 2026-12-09 |
| N118 | A guest sign-in from the UI makes a second guest | upstream | M2 | `TestN118_UIGuestNotNamed`, `TestSignInOutcomeNotes`, `TestN118_UIGuestIsTheSessions`, `TestN118_AddServerGuestLineNotSaved` | open, interim; found in the M2.3d2 spec review, 2026-12-09 |
| N119 | What a `retry_after` wait covers: the request, the method, or the user | upstream | M2 | `TestN119_WaitHoldsItsRoomOnly` | open, interim; clarification needed; found in the M2.4a2 spec review, 2026-12-10 |
| N120 | When the read cursor is held back at rows not loaded | ours | M2 | `TestN120_HeldBehindGap`, `TestN120_HeldBehindOlderRow`, `TestN120_HeldBehindFailure`, `TestN120_GapAboveRNotHeld`, `TestN120_DirectRoomNotHeld`, `TestN120_MovesOnceJoined`, `TestN120_ScrollingMovesNothing`, `TestN120_ZeroRNotHeld`, `TestN120_NotHeldDiscardedOrTopFailure`, `TestN120_HeldHint`, `TestN120_HeldBehindUntrackedFailure`, `TestN120_HeldBehindOlderRowAtLimit`, `TestN120_MiddleTrimGapHolds`, `TestN120_HeldHintWaitsForReconnected`, `TestServerCursorPassesGap` | open, interim; found in the M2.4b brief, 2026-12-11; revisit after feedback; M2.4c: the failure row of a room whose history went, the older row at the memory limit and a middle trim's gap hold R as the rule says; M3.8a1: the server's cursor passes the rows that hold a read by drawing |
| N121 | A gap or failure row after the room's newest message | ours | M2 | `TestN121_RowAfterNewestNotHeld`, `TestN121_OlderRowAboveOnlyMessageHeld` | open, interim; found in the M2.4b code and spec reviews, 2026-12-12; (a) decided by the user, 2026-12-12 |
| N122 | A failed room marked read past its tip C | ours | M2 | `TestN122_FailedMarkedPastCNotHeld`, `TestN122_FailedReadSentOnRecovery` | closed; decided by the user again, 2026-12-22 (M3.8a2, B5): `/read` and `Mark read past them` are sent at once, a read by viewing waits for the recovery |
| N123 | The older row holding a room with nothing missing | ours | M2 | `TestN123_OlderRowHoldsWithNothingMissing` | open, interim; found in the M2.4b code and spec reviews, 2026-12-12; (a) decided by the user, 2026-12-12 |
| N124 | A room asked for as private that comes back without `private: true` | upstream | M3 | `TestN124_PublicRoomNotOpened`, `TestN124_CheckAfterFollowEnds`, `TestN124_CheckEnds`, `TestN124_CheckKeepsOtherServersFollow`, `TestN124_PublicThreadNotOpened` | open, interim; found in the plan PR's spec review, 2026-12-11; interim answer: not opened, warned about, not left, M3.2a2, 2026-12-18; unchecked: a result with no valid `room_id` and a lost reply (the sidebar's lock the only sign; kept, the user), found in a2's spec review |
| N125 | The `server` value of a copied link when the address's query holds a secret | ours | M3 | `TestN125_LinkLeavesTheQueryOut`, `TestN125_LinkFindsServerWithAQuery`, `TestN125_LabelFindsServerWithAQuery` | answered (the user, 2026-12-23; M3.10b, B6, B7): copied without the query, and said; a followed link without one finds the listed server that has one, and so does its short label (M3.10f); found in the plan PR's spec review, 2026-12-11 |
| N126 | Learning in advance whether `room_join {user_id}` is supported | upstream | M3 | `TestN126_UnsupportedEndsMemberWrite` (the client's half, M3.2a1), `TestN126_InviteRemoveUnsupported` (the words, M3.2a4) | open; clarification needed; answered in part by `ext:permissions` (`add_members`), 2026-12-28; found in the plan PR's spec review, 2026-12-11; observed: aprond (`3b08304`) takes `room_join` and `room_leave` with a `user_id` and answers an unknown user with an error (`Unknown user "nobody"`), not `unsupported` (`handcheck/m3.2a4.hc`), M3.2a4, 2026-12-19 |
| N127 | Order of a new thread's `updated` and its first moved snapshot | upstream | M2 | `TestN127_RoomWithoutRecordTakesWatermarkAtFirstChange`, `TestN127_NoRoomsServerStartsAtZero`, `TestN127_ProvisionalMarkRetakenOnce`, `TestN127_RecordDoesNotMoveReadBackOrTrackedRoom`, `TestN127_ProvisionalFlagGoesWithMark`, `TestN127_ProvisionalFlagGoesAtAccountChange`, `TestN127_ProvisionalThreadThenJoined`, `TestN127_ProvisionalThreadThenRelisted`, `TestN127_RoomsAppearingEndsNoRoomsFallback`, `TestN127_RoomsDisappearingStartsNoRoomsFallback` | open, interim; clarification needed; found by the spec review of fix-thread-edit-unread, 2026-12-11 |
| N128 | The divider and your own messages after the saved cursor | ours | M2 | `TestN128_OwnMessageMovesDivider`, `TestN128_OwnMessageMovesDividerBackInView`, `TestN128_OwnMessageAfterViewComes`, `TestN128_OwnMessageAfterViewMovesSelection`, `TestN128_OwnMessageNoCursorOrAtR`, `TestN128_NewestOwnMessageCounts`, `TestN128_OwnMessageBounds`, `TestN128_YouFromTheView`, `TestN128_SwitchInInputDividerAfterOwnMessage`, `TestReadLogDividerOwn` | open, interim; refines N96; found in reads.log, 2026-12-10 |
| N129 | A message of the view part shown only by an edit in a middle trim's cut | ours | M2 | `TestN129_ViewPartShownByLogHidesUntilGapLoads` | open, interim; found in the M2.4c spec review, 2026-12-12; (a) a known limit |
| N130 | Reading down through a middle trim's gap until the count limit | ours | M2 | `TestN130_ReadingDownThroughGapFallsBackToInterim` | open, interim; found in the M2.4c spec review, 2026-12-12; (a) a known limit |
| N131 | A saved cursor below a room's first page: no fill at start | ours | M2 | `TestN131_SavedCursorBelowFirstPageIsNotFilledAtStart` | open, interim; found in the fix-closed-app-unread reviews, 2026-12-13; (a) a known limit |
| N133 | A notice that comes while its server's panel is open | ours | M2 | `TestN133_NoticeWhilePanelOpenSeen` | open, interim; found in the M2.4e2 reviews, 2026-12-13; (b) decided by the user, 2026-12-13 |
| N134 | A first dial that fails, and the welcome in the status bar | ours | M2 | `TestN134_FirstAnsweredConnectionShowsWelcome`, `TestN134_ServerFrameAnswers` | open, interim; found in the M2.4e2 reviews, 2026-12-13; (b) decided by the user, 2026-12-13 |
| N135 | A room-less notice without a sender reads as the client's own text | ours | M2 | `TestN135_SenderlessNoticeHasNoPrefix` | open, interim; found in the M2.4e2 spec review, 2026-12-13; (a) decided by the user, 2026-12-13 |
| N136 | Do a `room_update`'s joined members merge into the kept user objects? | ours | M2 | `TestN136_RoomUpdateMembersMerged` | open, interim; found in the M2.4f1 spec review, 2026-12-14; (b) decided by the user, 2026-12-14 |
| N137 | A kept name older than a later message's recorded `from` | upstream | M2 | `TestN137_KeptNameStaysAfterLeaving` | open, interim; found in the M2.4f1 spec review, 2026-12-14; (a) decided by the user, 2026-12-14 |
| N138 | A reactor with no kept user object shows as its `user_id` | ours | M2 | `TestN138_ViewReactorNotKeptShowsUserID` | open, interim; found in the M2.4f2 spec review, 2026-12-14; the brief's B5 |
| N139 | Length of room and user ids in the positions files | upstream | M2 | `TestN139_PositionsFileStaysWithinLimit`, `TestSaveHugeUserIDLosesItsEntry`, `TestSaveEmptiedUsersDoNotFillTheFile`, `TestSaveOverLimitDropsLongestActiveRoomsLast`, `TestSnapshotLeftOutIsForgotten`, `TestSaveOverLimitKeepsLiveUserRooms`, `TestSaveHugeDeadUserIDGoesBeforeLiveRooms`, `TestN139_TailChangeOfIdentitySaveKeepsNewUser`, `TestTailResumeKeepsLiveUserRooms`, `TestSnapshotLeftOutCountsLiveUser`, `TestStateKeepsSignedInUserRooms`, `TestStateCopyUserNamesNewUserLive` | open, interim; found in the fix-positions-file-over-limit spec review, 2026-12-16; ours: two accounts in one tail file, no warning; decided by the user, 2026-12-22 |
| N140 | A thread's `T` before it was opened, and a mark read | ours | M3 | `TestN140_ThreadChangedPastT`, `TestN140_ListingPastT`, `TestN140_FirstSeenPositionIsT`, `TestN140_OpeningClearsMark`, `TestN140_MarkReadOfThreadClearsMark`, `TestN140_NoMarkWithoutHistory`, `TestN140_OwnMessageIsNoNewsAfterListing`, `TestN140_OpeningSavesTAsShown`, `TestN140_LogRestartForgetsT`, `TestN140_MarkGoesWithCapability`, `TestN140_MarkReadPastOwnMessage`, `TestN140_MarkReadAllClearsThreadMark`, `TestN140_LogRestartWhileClosedForgetsT`, `TestN140_MarkReadInOpenedThreadSavesTAsShown`, `TestN140_LiveReactionMarksThread`, `TestN140_LiveMembershipMarksThread`, `TestN140_LogRestartInProcessForgetsT`, `TestN140_UpdatedLowerHeadKeepsT`, `TestN140_OwnReactionIsNoNews`, `TestN140_LogRestartKeepsOpenedThreadT`, `TestN140_ReactionWithBadFromStillCounts`, `TestServerCursorThreads` | open, interim; decided by the user, 2026-12-16 (M3.1a B4, B5); revisit with slice j (threads); M3.8a1: the server's cursor at or above the newest change clears the mark |
| N141 | A write that sets state, resent after `retry_after`: same params, or built again | ours | M3 | `TestN141_IntentResentUnchangedAfterWait`, `TestSaveStaleParamsRebuilt` | open, interim; found in the outbox refactor's spec review, 2026-12-16; revisit with the reactions slice; a save is built again under a new `id` when the message has a newer snapshot (M3.5a1) |
| N142 | A server that normalizes a value a write sets, and the "changed meanwhile" test | upstream | M3 | `TestN142_NickComparesExact`, `TestN142_NickIsAlreadyYours`, `TestN142_NickNewestWinsOverAWaitingWrite`, `TestN142_NickAfterTheOutboxIsDropped`, `TestN142_RoomSetExactNeverChanged`, `TestN142_RenameAlreadyHeld`, `TestN142_RenameQueuedWhenNotListed`, `TestN142_EditMentionsNormalizedNotChanged`, `TestN142_NickAfterStallDrop`, `TestN142_NickLongNameIsSent`, `TestN142_NickLongNameAfterALostReply`, `TestN142_CutNameNeverHolds`, `TestN142_NickLongNameIsNeverAlreadyYours` | open, interim; found in the outbox refactor's spec review, 2026-12-16; each write's slice pins its check; `me {name}`'s: M3.1b3 (B4), exact comparison, never `changed meanwhile`; `room_set`'s change: M3.2a1 (B2), the same; the UI's "already" at typing: M3.2a3 (B6), `TestN142_RenameAlreadyHeld`; the input checks only while live and listed, the user, 2026-12-19; a save's edit: exact, never `changed meanwhile` when the snapshot has its own text (M3.5a1) |
| N143 | A write that sets state in a room whose recovery failed | ours | M3 | `TestN143_IntentWaitsOnFailedRecovery`, `TestN143_WaitPastWindowExpires`, `TestN143_JoinLeaveSentOnFailedRecovery`, `TestN143_RoomWritesSentOnFailedRecovery`, `TestN143_SaveWithoutEditNotDoneOnFailedRecovery`, `TestN143_MovedSaveWaitsOnFailedRecovery`, `TestN143_MovedSaveGoesOnAfterRetry`, `TestN143_WaitWithOwnRoomFailedExpires`, `TestN143_MovedSaveWithoutEditNotDone`, `TestN143_StalledSaveWaitExpires`, `TestN143_ActionWaitsOnFailedRecovery` | open, interim; found in the outbox refactor's second code review; decided by the user, 2026-12-16: it waits; the first slice whose write sets state makes its row say why; a join or leave is written, not held (M3.1d1, decided by the user, 2026-12-17: its check reads only the sidebar); so are a room change, add and remove (M3.2a1, B4: a change reads only a joined room's record, an add or remove nothing); a save waits so for the room its message was moved to as well (decided by the user, 2026-12-23); the wait is unchanged; an action that fails at its turn and did not run ends (fix-refused-actions-end) |
| N144 | Line breaks in a `command`'s `body.text` | upstream | M3 | `TestN144_CommandKeepsLineBreaks` | open, interim; clarification needed; found in M3.1b2, 2026-12-16 (the user); observed: apron-server-go `3b08304`'s command parser (`commands.Parse`, `Cut`) splits at the first whitespace of any kind, a line break too, and keeps the rest, line breaks inside, as the arguments, by reading its source, 2026-12-16; the live check is `handcheck/m3.1b2.hc` and the PR's by-hand item |
| N145 | The link from a `~private` notice to the command it answers | upstream | M3 | `TestN145_PrivateNoticeWhileWritten`, `TestN145_RoomlessAnswerUnderItsLine`, `TestN145_RoomlessAnswerKeptOnFailure`, `TestN145_RoomlessAnswerWithNameWritten`, `TestN145_AnswerAfterTheRoomLeft`, `TestN145_NoLinkAfterStallDrop`, `TestN145_NoLinkToNextAfterStallDrop`, `TestN145_HoldKeptAfterFailure`, `TestN145_NoHoldAfterServerAnswer`, `TestN145_NoLinkToNextAfterDiscard`, `TestN145_DiscardHoldKept`, `TestN145_HeldNoticeOfAGoneRoom`, `TestN145_NoHoldWithoutAWrite`, `TestN145_HoldIsOneRooms`, `TestN145_HoldAfterQueuedAgain`, `TestN145_HoldIsTheCommandsRoom`, `TestN145_HoldKeptByRetryAfter`, `TestN145_HoldMovesToTheNewest`, `TestN145_NoHoldAfterATakeover`, `TestN145_ConnectionEndEndsHold`, `TestN145_OpenWrite`, `TestN145_OpenWriteOddReplies`, `TestN145_OpenWriteWhileWritten` | open, interim; after a command ends with a write open, no notice of its room (or with no room) is linked until the server answers a later one or the connection ends (fix-late-command-answer, the user, 2026-12-23); clarification needed; found in M3.1b2, 2026-12-16 (its brief, B16); interim, set in M3.1b4 (B5): linked while the command is written with no result and the rooms are the same (or both none), shown under its line in the server log; observed: aprond sends `/help`'s notice before its result, in the command's room, by reading its source, 2026-12-17; the live check is `handcheck/m3.1b4.hc`; linking while stalled and a roomless answer's 3 lines kept by the user, 2026-12-17 (N145's Cost) |
| N146 | A `command` to a connection without the capability: written and refused, or never written | upstream | M3 | `TestN146_CommandNeverWrittenWithoutCapability`, `TestInviteRemoveDone` (the no-rooms words of an add and a remove, M3.2a4), `TestN146_CommandWrittenThenCapabilityGone`, `TestN146_CommandWithoutRoomCapabilityGone`, `TestN146_StalledCommandRetryAfterCapabilityGone`, `TestN146_StalledCommandSecondRetryKeepsPendingCall`, `TestRequestErrorsSends`, `TestN146_JoinLeaveNeverWrittenWithoutRooms`, `TestN146_JoinWrittenThenRoomsGone`, `TestN146_StalledLeaveRetryAfterRoomsGone`, `TestN146_StalledLeaveSecondRetryKeepsPendingCall`, `TestN146_JoinLateErrorAfterSecondRetryBeforeStep`, `TestN146_CommandLateErrorUnderReplacedIDIgnored`, `TestN146_JoinLateErrorUnderReplacedIDIgnored`, `TestLeaveEnd`, `TestLeaveFailedWithoutRooms`, `TestN146_RoomWritesNeedRooms`, `TestN146_RoomSetWrittenThenRoomsGone`, `TestN146_CreateNoRooms`, `TestSaveNeedsEdit`, `TestReactionNeedsCapability`, `TestN146_UploadWithoutCapability`, `TestUploadFailWords` | open, interim; a message with a file without `embed:upload` fails as `NoUploads` and stays, written before or not (M4.2a2); a save without `edit` the same way, as `NoEdit` (M3.5a1, B6), unless step 1 finds it done; a reaction without `reactions` the same way, as `NoReactions`, written before or not (M3.6a1, B8), unless step 1 finds it done; `room_set`, and `room_join` and `room_leave` with a `user_id`, the same way (M3.2a1, B5, the user, 2026-12-18: `this server has no rooms to join or leave` for a write queued before the frame, `NoRoomsCapability` for one written before; their words are a2 to a4's; a2's for a create: `could not create #x: <server> has no rooms`, and `/create #x failed: this server has no rooms now; it may have been created already`, M3.2a2, B5 and B7); `room_join` and `room_leave` without `rooms` the same way (M3.1d1, found by its code and spec reviews: `this server has no rooms to join or leave`, or a failed row as `NoRoomsCapability`); the UI shows that end of a `/leave` queued before the frame as `could not leave #ops: this server has no rooms to join or leave`, M3.1d2, 2026-12-18 (`TestLeaveEnd`), and a `NoRoomsCapability` failure as `/leave #ops failed: this server has no rooms now; it may have left already`, the text agreed by the user, 2026-12-18 (`TestLeaveFailedWithoutRooms`); clarification needed; interim answer agreed by the user, 2026-12-16; found in the M3.1b2 spec review, 2026-12-16: `request-errors.json` writes it and takes `-32601`; interim: never written, it ends as the client's own error (`this server has no commands`), or as a failed row when written before; a retry of that row writes nothing, and a late reply of the first write resolves it; a move, deletion or reaction without its capability that did not run ends (fix-refused-actions-end) |
| N147 | A.3's "not preceded by a letter or digit": ASCII or any Unicode letter | upstream | M3 | `TestN147_HashAfterNonASCIILetterOpens`, `TestN147_AtAfterNonASCIILetterIsMention`, `TestN147_AtPopupAfterNonASCIILetter`, `TestN147_HashInTextAfterNonASCIILetter` | open, interim (the user's OK, 2026-12-17); found in the M3.1c2 code and spec reviews, 2026-12-17; interim: ASCII letters and digits (brief M3.1c2, B1): `é#o` opens the `#` popup, `tag#ops` does not; the same for an `@` that is a mention, `é@bob` gives `bob`, M3.3a1, 2026-12-19; and for a `#room_id` drawn in a message's text, M3.10b, 2026-12-23 |
| N148 | A legal `room_id` with no `#` form (§2.4 against A.3) | upstream | M3 | `TestN148_IDWithNoHashFormNotInserted`, `TestCompletionRoomsUnsafe`, `TestN148_UserIDWithNoAtFormNotMentioned`, `TestN148_RunSwallowsInnerAt`, `TestN148_UserIDWithNoAtFormNotInserted`, `TestCompletionPeopleTokenStart` | open, interim (the user's OK, 2026-12-17); found in the M3.1c2 spec review, 2026-12-17; interim: the user's B5 (M3.1c2, 2026-12-17): listed, marked `[≈]`, and never inserted, with its own notice; widened to `user_id`: one with a character outside A.3's set has no `@` form, can't be typed as a mention and is never sent, and in `@alice+@bob` (one A.3 run `alice+@bob`, no member) the inner `@bob` is no token, M3.3a1, 2026-12-19 (the user's OK); the `@` popup reads it so: it opens only at an `@` that starts a token (`@alice+@bo` opens nothing, `@bob@ho` completes `bob@host`), M3.3a2 |
| N149 | A command list kept for one `user_id`, asked per connection (`ext:command_list`) | upstream | M3 | `TestN149_KeptForOneUserID` | open, interim (the user, 2026-12-17: M3.1c4, B7, B8); found in M3.1c4's brief; interim: a list is kept across a reconnect as the same `user_id`, shown until the new connection's first `/` asks again, replaced by the answer and kept on a failure; dropped on another `user_id` (a tokenless guest's every connection included), sign-out, and a server frame without `ext:command_list` or `command`; a frame with `ext:command_list` and without `command` breaks the extension's rule and is never asked; observed: aprond (`3b08304`) lists `help`, `avatar`, `embed-terminal [<title>]` and `embed-append [<markdown>]` to every user, `kick` only to a room's creator or a moderator, `emoji add` only to a connection offered `ext:emoji`, by reading its source, 2026-12-17; the live check is `handcheck/m3.1c4.hc` |
| N150 | A live joiner's name is kept (N85) against `membership.json` step 27 | upstream | M3 | `TestN150_JoinerNameKept` | open, interim (the user, 2026-12-17: M3.1d1, B6); found by M3.1d1 when `membership.json` first ran; interim: keep N85's behavior; `TestSessionFixtures` leaves the fixture's `users` state out (`fixtureIgnored`) |
| N151 | What aprond answers to `room_join` of an unknown room, to `room_list` `not_joined`, to `room_set` and to `room_join` and `room_leave` with a `user_id` | observe | M3 | `TestIntegrationJoinLeave`, `TestIntegrationRoomWrites` | observed (M3.2a1, 2026-12-18, the same checkout `b9ca7aa`): `room_set` makes a room, a private one with `private: true` (it joins the creator, and the row has `private`), a rename and a description reach the record, `description: ""` takes the key out of the record; `room_join` with a `user_id` of the creator's room adds that user, and `room_leave` with one by a user who did not create the room is refused with `denied` and `Only the creator of <title> or a moderator can remove people from it`; from its source, not run: `denied` for adding to a room you have not joined, `too_large` for a title or description over its limits, `denied` past its private-room limit; observed: aprond (a checkout 13 commits after the hand-check pin `3b08304`, at `b9ca7aa`) answers `room_join` of an unknown room with `invalid_params` and the message `Unknown room "x"`, and `room_list` `not_joined` in its own order with `members`, 2026-12-17; the demo not observed; the switcher's hand check (`handcheck/m3.1d5.hc`, M3.1d5) counts on `members` for `1 member`; still open; observed (M3.7a3, 2026-12-21, the same checkout): `room_list` with `parent_room_id` and `not_joined` names a thread the user is not in, and no top-level room |
| N152 | A gap row asked from below at the memory limit loads from above | ours | M2 | `TestN152_GapFromBelowAtLimitLoadsNewer`, `TestN152_GapFromBelowAfterViewTrimLoadsNewer`, `TestN152_GapFromAboveAtLimitTrimsToNewest`, `TestN152_HeldGapLoadAtLimitStaysForward`, `TestN152_HeldGapLoadAtLimitOverReconnect`, `TestN152_GapRowFromBelowAtLimitAsks`, `TestN152_GapShrunkFromAboveHoldsR`, `TestN152_LoadAheadFromBelowAtLimitAsksOnce`, `TestN152_LoadAheadFromBelowAtLimitDroppedAsk`, `TestN152_LoadAheadFromAboveAtLimitKeepsUp`, `TestN152_LoadAheadFromBelowAtLimitTap`, `TestN152_GapLoadLimitDuringReconnect`, `TestN152_GapLoadLimitDuringShortWait`, `TestN152_GapLoadLimitDuringLongWait`, `TestN152_GapLoadLimitDuringReply`, `TestN152_GapPageAtLimitShrinksGap`, `TestN152_GapPageWhileRecovering`, `TestN152_GapLoadLimitLifts`, `TestN152_OlderRowLimitStops`, `TestN152_FillPageLimitStops`, `TestN152_GapLoadLimitWaitEndsNotLive`, `TestN152_GapGoneAtLimitDropped` | open, interim; decided by the user, 2026-12-18; spec-architect checked; a choice of ours, no spec rule; from the fixes `fix/gap-row-memory-limit` and `fix/gap-load-at-limit` |
| N153 | A `not_joined` answer can't say it is partial, and there is no lookup by title | upstream | M3 | `TestN153_PartialListingNoRoom`, `TestSwitchNJNoRoomsRows`, `TestSwitchThreadsStates`, `TestJoinIgnoresThreads` | open, interim; clarification needed; decided by the user, 2026-12-18; from `/join` (M3.1d3); the switcher's group and its `no room matches` take the listing as whole too, and the `no room` text points to `Ctrl+K` (M3.1d5); so is the answer for a room's threads, `and N more threads` counting only those past 500, and `/join` finds a thread not joined by its ID only (M3.7a3) |
| N154 | Where the position of missing messages sits when the tip's top is above every record delivered | ours | M2 | `TestN154_MissingAtTipTop`, `TestN154_LowerAtSeededTipNoHistory` | open, interim; found by the reviews of `fix/missing-after-position`; interim: no lower than the tip's top, as the no-history row; decided by the user, 2026-12-18 |
| N155 | Whether a recovery that queues another for a newer head clears the position of missing messages | ours | M2 | `TestN155_LowerUntilFollowUpRecovered` | open, interim; found by the second code review of `fix/missing-after-position`; interim: no, the queued recovery's completion clears it; decided by the user, 2026-12-18 |
| N156 | The order of a join's `room_update joined` and its answer, and a join of a room already joined | upstream | M3 | `TestN156_EitherOrderOpens`, `TestN156_ReactionWaitsForTheRoom`, `TestJoinEventOrders`, `TestJoiningWriteStates`, `TestReactionWithoutARoomList`, `TestChangeJoinsFirst`, `TestChangeChecksAfterTheRecovery`, `TestThreadJoinsFirst`, `TestChangeJoinStates`, `TestEveryChangeJoinStates` | open, interim; clarification needed; decided by the user, 2026-12-18; from `/join` opening (M3.1d4); a post that joins first (M3.10k1) goes at the answer, also with no record yet; a reaction waits there for the room's row and recovery, at most 30 s from the answer (decided by the user, 2026-12-25); an edit and a deletion wait as a reaction does, a new thread goes at the answer (M3.10k2) |
| N157 | How a reply's `retry_after` combines with an id-less one in force | upstream | M2 | `TestN157_IdRetryAfterWaitsTheLonger` | open, interim; the user's choice, 2026-12-18 |
| N158 | What a client writes to a server older than the version that defines a write | ours | M3 | `TestN158_OldServerRoomWrites`, `TestN158_SentThenOldServer`, `TestN158_RenameTopicOldServer`, `TestN158_InviteRemoveOldServer` | open, interim; the user's choice, 2026-12-18 (M3.2a1, B9); words for `ErrOldServer` of `/rename` and `/topic`, the user, 2026-12-19 (M3.2a3, B11, B12); of `/invite` and `/remove`, the user, 2026-12-19 (M3.2a4, B6, B10) |
| N159 | What a server frame without `status` does to the mutes, and how they are learned again | upstream | M2 | `TestN159_FirstFrameLeavesMutesToSignIn`, `TestStatusDroppedClearsMutes`, `TestStatusKeptKeepsMutes`, `TestN159_DropEndsWaitingMutes`, `TestN159_DropEndsWaitingStatus`, `TestN159_DropClearsThreadAndTimedPause`, `TestStatusDroppedWithCapability`, `TestStatusMuteLimitLineAfterDrop`, `TestN159_StatusIgnoredWhenNotListed`, `TestN159_RenameReplySetsNoStatus`, `TestN159_SignInSetsNoStatus`, `TestN159_IgnoredMutesLogNoLimit`, `TestN159_UserNoticeKeepsTheRest`, `TestN159_ListedAgainApplies`, `TestN159_SignInReadsTheLatestFrame`, `TestN159_LateEchoListedAgainApplies`, `TestN159_IgnoredLoggedOnce`, `TestN159_IgnoredInvisibleSendsReads`, `TestN159_BeforeTheSignIn`, `TestN159_HeldUntilListed`, `TestN159_HeldInvisible`, `TestN159_HeldListedBeforeLive`, `TestN159_HeldLatestWins`, `TestN159_NotHeld`, `TestN159_HeldOfAnotherAccount`, `TestN159_HeldEndsWithTheConnection`, `TestN159_HeldMutesCapped` | open, interim; clarification needed; from `fix/status-drop-keeps-mutes` (its reviews); (c) ignores them, or holds them until a frame first lists `status` (`fix/status-after-drop`; the user, 2026-12-26); the first frame's exception kept by the user's decision, 2026-12-19 |
| N160 | How many muted rooms a client keeps, and a `status` whose `room_id` is not a room id | ours | M2 | `TestStatusMuteInvalidRoomIgnored`, `TestStatusInvalidRoomIgnoredEverywhere`, `TestStatusMutedRoomsCapped`, `TestStatusMutedRoomIDBytesCapped`, `TestStatusMutedRoomsCapDefault`, `TestStatusMuteBytesFollowUnmute`, `TestStatusMuteLimitLineAfterDrop`, `TestStatusMuteLimitAtSignIn`, `TestStatusOwnMuteAtLimitNotEchoed`, `TestStatusOwnChangeAtLimitEchoed`, `TestStatusAndRoomsToggleVolume` | open, interim; the user's choice, 2026-12-19 (fix-client-status-timers-growth) |
| N161 | Whether a `room_update` from a server without `rooms` is applied | upstream | M3 | `TestN161_RoomUpdateWithoutRoomsIgnored`, `TestN161_LaterServerFrameDropsRooms`, `TestN161_RelistNotSentAfterRoomsWent`, `TestRoomListFullListingSupersedesRelists` | open, interim; clarification needed; the user's choice, 2026-12-19 (fix ui-rooms-learned-cap) |
| N162 | A thread joined while its parent is not joined | upstream | M3 | `TestN162_ThreadUnderRowlessParentGetsNoRow`, `TestN162_OnePredicateWithFlag` | open, interim; clarification needed; found in fix joined-rooms-cap, 2026-12-19 |
| N163 | What an id'd `retry_after` or `denied` means for a repeat request on a live connection | upstream | M3 | `TestN163_RetryAfterRefusesThatRequestOnly`, `TestN163_DeniedRelistRefusesRelistsOnly`, `TestMemberAskWaits`, `TestMemberAskAgain` | open, interim; clarification needed; found in fix joined-rooms-cap, 2026-12-19 |
| N164 | The `room_id` filter of `room_list`: a server that ignores it, a room the user cannot see, `filter` with it | upstream | M3 | `TestN164_FilterIgnoredIsNoListing`, `TestN164_RoomNotNamedIsNoLongerJoined`, `TestRoomListInvalidParamsKeepsPositionAndCursor`, `TestRoomListRelistReplyTable`, `TestN164_AskStops`, `TestN164_AskAnswerTooLarge`, `TestN164_EnterAsk`, `TestN164_EnterAskBetweenTooLarge`, `TestN164_MembersAsked`, `TestMemberAskTooLarge`, `TestMemberAskOrders` | open, interim; observe: aprond honors `room_id` and answers a room the user cannot see with `invalid_params` (`aprond/rooms.go`, `listRooms`, read 2026-12-19); the asks for a title (M3.10e) stop for the session after two ends in a row on a frame too large (the user, 2026-12-23); the member list's ask (M4.4a5) fails after two connections without an answer; clarification needed; found in fix joined-rooms-cap, 2026-12-19 |
| N165 | Whether a room record's `latest_log_id` covers every record sent before the reply | upstream | M3 | `TestN165_HeadReachesEveryRecordSeen`, `TestN165_ReadRoomStaleHeadAtJoin`, `TestRoomListWaitingRoomPrintsNothingThenOnce`, `TestRoomListSeededRoomCutDropsItsBuffer`, `TestRoomListWatchedRowlessRoomStartsPastLiveRecords`, `TestRoomListWatchedHeldThreadRecoversPastLiveRecords`, `TestN3_WaitingRoomBelowItsPositionRestarts`, `TestN3_CutLiveRoomAdoptedWithStaleRecordIsNotRestarted`, `TestN3_CutRoomBufferedRecordStaleRecordIsNotRestarted`, `TestN3_WaitingRoomRestartPagesWhatItDropped`, `TestN3_CutRoomKeepsTipReconnectToResetLogRestarts` | open, interim; clarification needed; found in fix joined-rooms-cap, 2026-12-19; M3.10h: also at the join of a room read without joining |
| N166 | Whether `@property` in a code span stays out of mentions for the code span or because no such user (§3.5.5) | upstream | M3 | `TestN166_CodeSpanTokenCounts` | open, interim (the user's OK, 2026-12-19); found in the M3.3a1 spec review, 2026-12-19; interim: code spans count (the user's B5) |
| N167 | How a composer fills a command's mentions for users outside the room or unknown to the client (§4.1) | upstream | M3 | `TestN167_CommandSendsEveryToken` | open, interim (the user's OK, 2026-12-19); found in the M3.3a1 spec review, 2026-12-19; interim: a command carries every A.3 token, not `@&`, not in a URL; aprond's `/webhook remove @bot` acts on the caller without a mention |
| N168 | A complete user object with no `name` field: the name cleared, or absent so the sender's `from` name shows (§3.3.1) | upstream | M3 | `TestN168_CompleteObjectWithoutNameFallsBack`, `TestN168_YourAbsentNameStaysCleared`, `TestN168_AbsentUserHasNoPeopleName`, `TestN168_AbsentCarriedByRenameAndOldIDs`, `TestN168_MergeNamesAbsentUser`, `TestSessionFixtures`, `TestN168_TypingNameStandsIn`, `TestN168_QuotedAuthorAbsentName`, `TestN168_MemberListRecordedName`, `TestN168_MemberAnswerName`, `TestN86_KeptNameBeforeRecorded`, `TestN168_NotifySenderAbsentName` | open, interim; answered by the user, 2026-12-20 (M3.3a3, B10): follow §3.3.1 and `users.json`, for another user's message the pane shows the recorded name when the kept name is absent; you, the people index and room titles take none, but for a sender the index knows only by their messages (N86); a cleared name (`""`, a merge) does not; found by M3.3a3 when `users.json` first ran, 2026-12-19; `TestSessionFixtures` leaves out only `users.dana` (N150, N87); a banner's sender falls back the same (M4.5a) |
| N169 | A reply whose target was deleted while it was written: sent as is, or refused (§3.5.4: `reply_to.message_id` MUST refer to an existing message; is a tombstone one?) | upstream | M3 | `TestN169_ReplyToDeletedStillSends`, `TestN169_TryAgainReplyToDeletedStillSends`, `TestN169_AttachedReplyToDeletedStillSends` | open, interim; the user, 2026-12-20 (M3.4a1, B14): the reply is sent as is, a refusal fails the row with the server's message (DESIGN §5.4) and `e` brings it back with its reply; a failed upload's `Try again` sends the first message's reply the same way (M4.2a9); not yet seen on apron-go/11 or the demo; a reply with an attached file is sent as is too (M4.2b1) |
| N170 | A folded message hides its cards, an `append`'s label and `(edited)` past its tenth body line (§3.5.2; N7) | ours | M3 | `TestN170_FoldHidesLabelsAndEdited`, `TestN170_CardFolds`, `TestN170_OtherCardFolds` | open, interim; found in the M3.4a2 spec review, 2026-12-20; interim: hidden until unfolded or shown as text (`Read as plain text` in the menu, or `v` where the message has no picture to show; M4.1e3), the marker counts them; decided by the user, 2026-12-20: kept, the marker names nothing more |
| N171 | An edit or a move of a message that is a tombstone: a save on one may bring it back (§4.13); the client refuses | ours | M3 | `TestN171_SaveOfDeletedFailsChanged`, `TestN171_ReactionOfDeletedFailsChanged`, `TestEditFailureRows`, `TestDeleteRefusals`, `TestDeleteRechecks`, `TestDeleteYes`, `TestDeleteBlocksEdit`, `TestMoveRefusals`, `TestMoveRechecks`, `TestMoveFailureRows` | open, interim; the user, 2026-12-20 (M3.5a1, B4): the save fails `changed meanwhile` and is not sent; a delete of a tombstone holds; M3.5a3: `d` on a tombstone, and `y` after one arrived, say `already deleted` and send nothing, and `e` waits out a pending delete (`still deleting this message`) and refuses after a failed one that may have been written (`may be deleted already — d on the row under it discards the delete`); M3.5a4: the menu's move on a tombstone, and Enter in the picker after one arrived, say `can't move a deleted message` and send nothing, and a move that failed `changed meanwhile` is `failed: deleted meanwhile` with `d discard` only; M3.6a1 (B5): a reaction to a tombstone fails `changed meanwhile`, not sent; such a move or reaction ends with a box unless it may have run (fix-refused-actions-end) |
| N172 | A top-level member of a snapshot that the client does not know, in a save: client field or not (§4.4, §4.13) | upstream | M3 | `TestN172_UnknownTopLevelKeyNotSent` | open, interim; the user, 2026-12-20 (M3.5a1, B8): not sent, as the wire README's exact save params require (PROTOCOL.md does not say); a save carries `message_id`, `room_id`, `body`, a bare `reply_to` and `deleted` only; not yet seen on apron-go/11 or the demo |
| N173 | An escape spelled with control references in a code span, code block (kept as written by CommonMark), autolink or bare URL (kept by goldmark): drawn as written or taken out as one `␛` (§3.5.2, §5.4, A.3) | ours | M3 | `TestN173_ReferenceEscapeTakenOutInCode` | open, interim; the user, 2026-12-20 (fix-charref-escape-markdown, F3): taken out there too, except after a backslash; what the web client draws is not observed |
| N174 | What a save sends as `body.mentions`: the new text's mentions, or the snapshot's kept (§4.4, §3.5.5, A.3) | upstream | M3 | `TestN174_EditMentionsFromNewText` | open, interim; the user, 2026-12-20 (M3.5a2, B8): the mentions of the new text by a post's rule (M3.3a1), the list replacing the snapshot's; found in the M3.5a2 spec review, 2026-12-20; decided by the user, 2026-12-20: the new text only, snapshot mentions without a token dropped; not yet seen on apron-go/11 or the demo |
| N175 | Whose messages a client may save (edit, delete, move): the spec does not say (§4.4) | upstream | M3 | `TestN175_OwnMessagesOnly`, `TestN175_MoveLeftToServer` | open, interim; the user, 2026-12-20 (M3.5a3, B15): your own messages only (`can't edit someone else's message`, `can't delete someone else's message`), any other case left to the server's `denied`; M3.5a4, B2 (the user, 2026-12-20): the menu's move is tried on anyone's message, the server decides and its `denied` ends the move, said in a refusal's box (fix-refused-actions-end); found in the M3.5a3 reviews, 2026-12-20; not yet seen on apron-go/11 or the demo; answered in part by `ext:permissions` (`move_any`, `delete_any`) and `ext:editors`, 2026-12-28: a move of anyone's message goes past the extension's fallback, by the user's choice above |
| N176 | A move the server answers with a result and does not do: the message stays in its room (§4.4) | upstream | M3 | `TestN176_KeptInRoomWarns`, `TestMoveDoneAfterLeaving` | open, interim; the user, 2026-12-20 (M3.5a4, B9, B10): the bar warns `not moved: the server kept the message in #design` when the message is still in the watched room's view 2 s after the answer (after you left the room it says `moved to`); read from aprond's code (`aprond/messages.go`, a shared-text editor's move under `ext:editors`), not observed; not yet seen on apron-go/11 or the demo |
| N177 | An edit loads a message's text with its tabs and without what it can't hold (§4.4) | ours | M3 | `TestN177_EditLoadKeepsTabsDropsEscapes` | open, interim; decided by the user, 2026-12-21 (fix-edit-load-keeps-tabs): `e` loads `body.text` with only removals (escape sequences, controls, bidi controls, U+FEFF, prepended concatenation marks such as U+0600) and line ends made `\n` (`\r\n`, a lone `\r`, U+2028/2029), no `␛` or `◌`; a tab stays and is drawn to the next stop of 4 from its row's start; a tab typed or pasted stays a space; the bar warns `hidden characters removed` once when the load differs in more than line ends; found in the spec review of M3.5a2 |
| N178 | Whether a reaction's broadcast comes before or after its result (§4.7) | upstream | M3 | `TestN178_ResultBeforeBroadcast`, `TestN178_ThreeQuickPicks`, `TestN178_RecordBeforeResult`, `TestN178_EchoOfLaterSet`, `TestN178_UnansweredNotMine`, `TestN178_ListYieldsToCutSet`, `TestN178_OtherClientAfterEchoes` | open, interim; the user, 2026-12-20 (M3.6a1, B7), the list 2026-12-21: per message, the sets my reactions wrote and got their result for that no record has shown yet; a record equal to one is its echo, equal to none another client's (the list cleared, the store's set wins); my set is the list's newest, else the store's; the list ends with the connection; not observed on apron-go/11 or the demo (the spec's example and `reactions.json` put the broadcast first) |
| N179 | A reaction carries the whole set, and a client cannot read its own: one built from a set held stale undoes another client's change (§4.7) | upstream | M3 | `TestN179_ReactionOnOldEditedMessage`, `TestN179_ReactionAboveGap`, `TestN179_SetBehind` (and those in the entry) | open, interim; the user, 2026-12-21: refused where history can be loaded and my set may be behind; else built from the set as held; not observed on apron-go/11 or the demo; a refused one that did not run ends and holds nothing (fix-refused-actions-end) |
| N180 | The reaction picker where the brief and the mockup are silent: on a pane too short for its box, the keys that still work in it, and a recent line wider than the box (D§8.6, UX-16) | ours | M3 | `TestN180_QuitAndRedrawWorkInReact`, `TestN180_ShortPaneNoBox`, `TestN180_NarrowRecentLine`, `TestN180_SearchRows`, `TestN180_SearchShrinks`, `TestN180_NewerJoinsQuoted` | open, interim; decided by the user, 2026-12-21 (M3.6a2; found at its build and by its code review): Ctrl+C and Ctrl+L work in the REACT mode; on a pane under four rows no box is drawn, the keys work and the hint says them; where the recent line is wider than the box, its spaces go; with the `:` search (M3.6a3) a short pane gives up the list, then the recent line, then refuses `:`, and a joined emoji or flag newer than the emoji table is listed in quotes |
| N181 | `activity` from a server that does not list it (§4, §4.6) | upstream | M3 | `TestN181_ActivityWithoutCapabilityIgnored`, `TestTypingIgnored`, `TestTypingForgotten` | open, interim; clarification needed; the user's choice, 2026-12-22 (M3.8a1, B10): ignored, as a `room_update` without `rooms` (N161); not seen on a real server |
| N182 | A read cursor for a room the user has not joined (§3.4, §4.2.1, §4.6) | upstream | M3 | `TestN182_ServerCursorOfRoomNotJoinedIgnored`, `TestTypingIgnored` | open, interim; the user's choice, 2026-12-22 (M3.8a1, B10): ignored on a server with `rooms`; aprond sends yours for those rooms too (read from its code, not observed) |
| N183 | A read cursor with no `from` (§4.6) | upstream | M3 | `TestN183_ServerCursorWithoutFromIgnored`, `TestTypingIgnored` | open, interim; the user's choice, 2026-12-22 (M3.8a1, B6): ignored; observed: aprond sends `from` (N14) |
| N184 | A read cursor that names no message the room holds, past its newest one included (§4.6) | upstream | M3 | `TestN184_ServerCursorOfUnknownMessageTaken` | open, interim; the user's choice, 2026-12-22 (M3.8a1, B9): taken and saved as it is; aprond refuses one that names no message of the room (read from its code, not observed) |
| N185 | A read cursor of a user whose chosen status is `invisible` (§4.5.1, §4.6) | upstream | M3 | `TestN185_InvisibleSendsNoCursor` | open, interim; clarification needed; the user's choice, 2026-12-22 (M3.8a2, B4): none is sent; `ext:settings` makes it the server's part, open is a server without it; aprond (`b9ca7aa`) relays a cursor to the whole room without looking at the status, and lists `ext:settings` only with a private-room limit: with one, it departs from the extension (read from its code, not observed) |
| N186 | What a connection that starts unattended reports as `idle` (§4.5.3) | upstream | M3 | `TestN186_FocusOutAtSignInCountsFromLastInput` | open, interim; clarification needed; the user's choice, 2026-12-22 (M3.9a, B3): the seconds since the last input, also where only focus is out; not observed on a real server |
| N187 | The status bar names a typist whose name another user has by `@user_id` alone (§3.3.1: `Name (@user_id)`) | ours | M3 | `TestN187_SharedNameShownByID`, `TestN187_SenderHasTheTypistsName`, `TestN187_EarlierIDInThePaneIsTheTypist` | open, interim; the user's choice, 2026-12-22 (M3.9b1, B2), confirmed that day with the MUST known: the ID alone; found to depart from §3.3.1's MUST by the slice's spec review, 2026-12-22 |
| N188 | Which `message` is the "new message" that ends its author's typing (§4.6) | upstream | M3 | `TestN188_OnlyAnOriginalMessageEndsTyping` | open, interim; the user's choice, 2026-12-22 (M3.9b1, B4): one whose `log_id` is its `message_id`; no edit, deletion, move or notice |
| N189 | Whether a message in another room or thread ends its author's typing (§4.6) | upstream | M3 | `TestN189_MessageEndsTypingInItsRoomOnly` | open, interim; the user's choice, 2026-12-22 (M3.9b1, B4): no, only one in the same room or thread |
| N190 | A `typing` that is negative, no number, or a fraction (§4.6) | upstream | M3 | `TestN190_TypingThatIsNoTimeCountsAsAbsent` | open, interim; the user's choice, 2026-12-22 (M3.9b1, B3): negative or no number counts as absent; a fraction counts |
| N191 | A client's `typing` while its user's chosen status is `invisible` (§4.5.1, §4.6) | upstream | M3 | `TestN191_InvisibleSendsNoTyping` | open, interim; clarification needed; the user's choice, 2026-12-22 (M3.9b2, B5): none is sent, and a told room gets a `0`; aprond (`3b08304`) relays it without looking at the status (read from its code, not observed) |
| N192 | A `typing` for the default room without a `room_id`, on a server without `rooms` (§3.5.1, §4.6) | upstream | M3 | `TestN192_ServersOwnRowSendsNoTyping` | open, interim; clarification needed; the user's choice, 2026-12-22 (M3.9b2, B12): nothing is sent |
| N193 | Which addresses are an Apron link's `https` form (A.4, §5.4) | upstream | M3 | `TestN193_AnyAddressOnTheApronHostIsOnlyCopied`, `TestN193_OnlyTheSpecFormIsFollowed`, `TestN193_EnvBrowserNeverGetsTheApronHost` | open, interim; the user's choices: no `http` or `https` address whose host is `link.apron.chat` is opened in a browser (2026-12-22, M3.10a2), nor through `$BROWSER` (M3.10c); only the spec's form is followed (2026-12-23, M3.10a3) |
| N194 | An `upload` embed's `url`, or any other embed's that is no `append`, that is on another origin, or relative (§4.8, §4.8.4) | upstream | M3 | `TestN194_UploadAddressListedAsSent`, `TestCardHintMatchesLinks`, `TestOtherCardHintWhereListed`, `TestLinksOtherEmbeds` | open, interim (M3.10a2, B5; since M4.6a for every embed with a card): `o` lists it, whatever its origin, not resolved (B16: in one that is no web address, what the terminal can't draw as sent is percent-encoded, and a host outside ASCII is shown in ASCII); a relative one is only copied; aprond (`b9ca7aa`) sends an absolute one (read from its code, not observed) |
| N195 | An Apron link whose keys don't decode, whose first `server` is no address, or whose first `room` is no `room_id` or holds U+2800 (A.4, §2.4, §5.4) | upstream | M3 | `TestN195_UnreadableLinkIsNotFollowed`, `TestLabelWhereALinkLeads` | open, interim (M3.10a3, B5; the `room` part is the user's choice, 2026-12-23): not followed, only copied, and said to be unreadable; no later `server` or `room` is tried; so a real room whose ID holds U+2800, which §2.4 allows, can't be followed; an ID without blanks is still shown as a name; in a message such a link keeps its address, with no short label (M3.10f) |
| N196 | How often a client may send `typing`, and how a server says that it was too often (§1.1, §4.6) | upstream | M3 | `TestN196_TypingUpdatesAreCappedPerSession` | open, interim; clarification needed; the user's choice, 2026-12-23 (docs/briefs/fix-typing-send-limit.md, F1 to F4): `typing: 15`, again after 12 s, and at most 8 updates in 60 s for each session; observed: a private notice in the room, "Typing updates are limited to 10 per minute, so others may not see you typing for a moment.", the public demo, 2026-12-23; aprond (`b9ca7aa`) drops what is over its own limit without a word (read from its code, not observed) |
| N197 | Which rooms not joined are "known", and for how long (A.3, §4.2.1, §4.2.3) | upstream | M3 | `TestN197_KnownRoomStays`, `TestN197_AskOrders`, `TestN197_AskAnswerOlder`, `TestN197_EnterAskKnows` | open, interim (M3.10d, B2, the user's choice, 2026-12-23, and B5; M3.10e): one that any list of rooms or threads not joined named since the sign-in, or the server answered an ask about, up to 500 of earlier ones, with its last title, also after it was deleted or made private; `updated` gives a known room its new title (the user, 2026-12-23) and teaches no other; an ask's answer older than a record held does not undo it (§2.3; the user, 2026-12-23), a list's still counts as it arrives |
| N198 | Two frames with one `id` on one connection: one reply or two (§1.1, §1.2) | upstream | M3 | `TestN198_ErrorThenOtherReply`, `TestN198_OddReplyThenOtherReply`, `TestN145_OpenWriteOddReplies`, `TestN198_ActionEndsAtFirstError` | open, interim; clarification needed; a result is final, and after an error one more reply is awaited, never more than frames written (the user, 2026-12-23), but a move, a deletion or a reaction ends at its first error and a late result is dropped (fix-refused-actions-end); observe: what aprond answers to a retry of a stalled write (not observed yet) |
| N199 | Whether `history` answers for a visible room that is not joined (§4.3, §4.2.1, §5.3) | upstream | M3 | `TestN199_HistoryOfRoomNotJoined`, `TestN199_ReadRefusedOrUnanswered`, `TestN199_ReadRoomEditIsNotNewer`, `TestOpenToReadFailed`, `TestApronOpenTable`, `TestApronOpenWaitTable`, `TestApronOpenOrders`, `TestApronOpenFakeserver`, `TestPostJoinsFirst`, `TestN199_OddJoinAnswerFailsTheWrite`, `TestChangeJoinsFirst`, `TestThreadJoinsFirst`, `TestJoinChangeAsks` | open, interim (M3.10h): asked (by the UI since M3.10i, which shows the message, and by an Apron link since M3.10j1), and any refusal fails the read with the server's message apart; `nothing new` means that no newer message came, also when an edit changed the pane (the user, 2026-12-24); observed: aprond (2026-12-24) answers for a room and a thread not joined, and refuses an unknown room with `Unknown room "<id>"`; the public demo (2026-12-24) answers for both too |
| N200 | What a file card shows of an `upload` that has `og`: which title, whose media type, and whether it is still pending (§4.8.1, §4.8.4) | upstream | M3 | `TestN200_CardTitle`, `TestN200_CardType`, `TestN200_CardPending`, `TestN200_OtherCardTitle` | open, interim; the brief's decisions, 2026-12-26 (M3.12a, B2 to B4): `title` before `og.title` (for every embed's card, M4.6a); the type of `og.video`, else `og.audio`, as the file's; pending until `url`, also with `og`; not observed on aprond or the demo |
| N201 | Which origin a client that is no web page may load `og` media from, and a relative `og.image.url` (§4.8.1, §5.5) | upstream | M3 | `TestN201_PreviewOnlyFromTheServersOwnOrigin`, `TestN201_PreviewFromAListedOrigin`, `TestOriginEntries`, `TestLoopbackEntries`, `TestServerMediaOrigins`, `TestMediaListOfASession`, `TestHasPreview`, `TestPreviewNoneTakesNoPlace`; with nobody asking: `TestN201_ListedAddressesLoadByThemselvesButYourOwnNetwork`, `TestOwnNetworkRanges`, `TestOwnNetworkJudgesWhatItDials`, `TestOwnNetworkNotTheServersOwn` | open, interim (M3.12b, B2; M3.12d): that of the server's WebSocket address, `https` for `wss` and `http` for `ws`, and with `ext:media` those of `ext.media.origins`, an entry with anything after the port (even `/`) ignored, a loopback entry counted only from a loopback server, an entry on `0.0.0.0`, `::`, or the IPv4-mapped form of those or of `127.0.0.0/8` never counted (confirmed by the user, 2026-12-27), and the last list kept through a reconnect; a relative one is not resolved; otherwise there is no preview, and no failure is said; a picture that nobody asked for (M4.3a2, `auto_pictures`) is loaded from these too, but a listed one on your own network waits for `p`; aprond (`b9ca7aa`) sends its base address and a path, so an absolute one (read from its code, not observed); observed: the demo (2026-12-27) sends absolute ones on `media.apron.chat`, which its `ext.media.origins` lists |
| N202 | An `@id` that apron-tui draws inside a removed escape sequence: is it a mention (§3.5.5, A.3) | ours | M3 | `TestN202_HiddenMentionNotSent`, `TestN202_PickedHiddenMentionNotSent`, `TestN202_EditHiddenMentionNotSent`, `TestN202_PlainEditKeepsEveryMention`, `TestN202_EditFollowsFormatChange`, `TestN202_DeletedEditKeepsItsFormat`, `TestN202_SentTextDecidesMarkdown`, `TestN202_CommandKeepsEveryMention`, `TestN202_LinkTitleMentionSent` | open, interim: no, so it is not in `body.mentions` (the user, 2026-12-26) |
| N203 | A name, a role and a status with no length limit, roles with no number (§3.3.1, §5.6) | upstream | M3 | `TestN203_KeptNameCut`, `TestN203_YourNameIsToldCut`, `TestN203_KeptRolesAndStatusCut`, `TestN203_ListedRoleAndStatusCut` | open, interim: a name is kept up to 4 096 bytes (the user, 2026-12-26: fix-kept-users-byte-cap's F2); a role and a status up to 256 bytes, and 16 roles of a user (M4.4a1, B7); the member list shows 16 cells of a role and of an unknown status, and on a narrow row fewer roles or none (M4.4a3, B8, B9) |
| N204 | Files in one message without an `embed_id`, or with the same one (§4.8.1, §4.8.2) | upstream | M3 | `TestN204_FilesWithoutTheirOwnID`, `TestN204_ViewPictureFollowsThePlace`, `TestN204_ClosedPictureWithoutItsOwnID`, `TestN204_SeveralFilesWithoutTheirOwnEmbedID` | open, interim (M3.12c2; the `v` view's picture, M3.12e1; a closed picture, M4.3b): told apart by their place among the message's files, a closed one by its address too; not observed; of a file you send with others, such an `embed_id` says nothing and keeps the message while its embed is there (M4.2b2) |
| N205 | Whether a client that shows `og.image` also shows its `alt`, and uses its `width` and `height` (§4.8.1) | upstream | M3 | `TestN205_PreviewAltAndSizeNotUsed`, `TestN205_StatedSizeKeepsRows` | open, interim (M3.12c2, M4.3b): the `alt` is not read; the stated size, as whole numbers in any JSON form, keeps rows free with `show`; the picture that came decides the box; not observed on a server; aprond's code states the size as the file stores it |
| N206 | What the answer to a write means: a 2xx before the whole file is sent, a reason with no `text/plain`, a 3xx or 101 (§4.8.3) | upstream | M4 | `TestN206_EarlySuccess`, `TestN206_PutAnswers`, `TestPutRedirectNotFollowed` | open, interim (M4.2a1): any 2xx is a success whenever it comes, a reason counts only as `text/plain`, a 3xx is an error and is not followed, a 101 is a refusal; not observed |
| N207 | An emptied file from the draft's editor whose place is gone | ours | M4 | `TestN207_EmptiedTextNowhereToGo` | open, interim (M4.1d2): nothing is said, and `Ctrl+Y` keeps what it held |
| N208 | Who an edit's banner names: the snapshot does not say who saved it (§4.4) | upstream | M4 | `TestN208_EditBannerNamesTheAuthor` | open, interim (M4.5a, B12): the message's author |
| N209 | What a card says of an embed the client does not draw: a kind's name that reads like a host, when that name may go, what of `og` is shown, and the host of a `terminal` or `actions` (§3.5.2, §4.8, §4.8.1, §4.8.2, C.3) | ours | M4 | `TestN209_OtherCardKindAndHost`, `TestOtherCardWidthProperty`, `TestOtherCardSecondRow`, `TestOtherCardViewRows`, `TestOtherCardViewSecondRowIndent` | open, interim (M4.6a): the name where it is a plain word (ASCII letters, digits, `-`, `_`), else `embed` (the planner, 2027-01-02), before the host; it goes first in a short row; of `og` the title, the description and the site's name; no host for those two on any server |
| N210 | A `terminal` embed that waits for its writer, in a client that does not draw terminals (§3.5.2, §4.8.5, §4.8.6) | ours | M4 | `TestN210_TerminalCardSaysNoState` | open, interim (M4.6a, B8): a card with no word on its state, until terminals are built; not observed |
| N9, N14, N16, N132 | — | — | — | — | closed (see Closed) |

Status values: `open, interim` → `observed: <what, where, date>` (evidence
recorded, still open) → `asked upstream: <issue link>` → `closed: <reason>`.

## Open

### N1. A terminal cannot isolate text direction (§3.5.2, §5.4)

§3.5.2 says clients SHOULD isolate the direction of each user-written string,
and SHOULD ignore U+202A–U+202E. A cell-based terminal UI has no isolation
primitive, and writing U+2068/U+2069 around strings depends on the terminal.
Unbalanced isolates (U+2066–U+2069) or marks (U+200E, U+200F, U+061C) inside a
name could still reorder the rest of a row on a terminal that applies the
bidirectional algorithm.

- Question: what should a client without isolation do with the other
  bidirectional controls?
- Interim (owner's decision 6): remove all of them (U+202A–U+202E,
  U+2066–U+2069, U+200E, U+200F, U+061C) from every server string and from
  the text that the user sends. A view overlay shows what was removed as
  placeholders such as `⟨U+202E⟩`. Design §9.1, §8.6.
- Code: `internal/sanitize` (`isBidi`, used by `Line`, `Ident`, `Block`,
  `Outgoing`, and `Key`). The view overlay's placeholders are done (slice
  M2.4f2, D§8.6): `sanitize.BlockShown` shows each removed character as
  `⟨U+202E⟩`, drawn in reverse video in `v`'s overlay
  (`TestN1_ViewShowsPlaceholders`). The placeholders are for the
  message's body (its text) only: names, the reply quote, the embed
  labels and the reaction keys are drawn without them (brief
  `docs/briefs/M2.4f2.md`, B3; out of the slice's scope).
- Known cost: removing U+200E/U+200F from outgoing text can change how a
  mixed-direction message from this client looks in clients that do isolate.
- A banner (slice M4.5a) is drawn by the desktop, outside the cells, and a
  desktop does apply the bidirectional algorithm. Interim: the same. Every
  control is removed, and no isolate is written around a name, since terminals
  and notification services differ in what they pass on. Cost: a right-to-left
  name can move the separator or the digits beside it. Code and test: `Plain`
  in `internal/notify/banner.go`; `TestN1_BannerHasNoBidiControls`.

### N2. Room records without `log_id` (§2.3, §3.4, §4.3.3)

`log_id` on room records is required only with capability `history`. §2.3 keeps
"the record with the greatest `log_id`", which does not say what to do without
one. The shared fixtures (`tests/fixtures/wire/README.md`) say such a record
always replaces.

- Interim: a room record without `log_id` always replaces the stored one. On
  a server with `history`, a missing `log_id` breaks the MUST of §4.3.3, so it
  is also logged as a server error. Design §4.2.
- Observed (M1.1b, 2026-12-01): the demo (`apron-cloudflare-demo/11`) and
  apron-go/11 (apron-server-go `3b08304`) send `log_id` on every record of a
  `room_list` result. Records without one were not seen.

### N3. A room whose `latest_log_id` is below the client's checkpoint (§2.1, §4.3.5)

Rewritten after the protocol review (m4). The first version assumed that a
server that restarts with an empty store shows a head below the client's
checkpoint. That premise was wrong: a `log_id` is Unix epoch milliseconds,
`max(now, last + 1)` (§2.1), so a restarted store issues **larger** IDs. That
case shows up as a floor past the checkpoint (`history_log_id > C + 1`), which
§4.3.5's last paragraph covers and Design §6.4 step 2 handles.

A head below the checkpoint can still happen: the server's clock went back, or
another server took over the address. §4.3.5 does not cover it.

- Question: is "head below checkpoint" a defined signal that the log is not
  the one the checkpoint came from?
- Interim: yes, as a defensive check only. Compare the `latest_log_id` of the
  current room record frame (not the greatest value ever seen) with the
  checkpoint. If it is lower, drop the checkpoint and the coverage, clear the
  room, and recover as a new room. The read cursor is forgotten, with the
  saved one (N96, N101): the new log's ids need not pass it. Design §6.4
  step 1. (Corrected 2026-12-16: this said the cursor was kept, which the
  code never did.)
- The log epoch (2026-12-16; docs/DESIGN.md §4.5): the session keeps an
  epoch for each room, from one counter of the process that only grows
  (0 is none). It is the process's, not the session's, so a new session
  (a sign-in again, a connection made again) never gives a room an epoch
  the UI still holds from the one before (found by the code and spec
  reviews of the fix). A room's epoch is the larger of the account's and
  the room's restart epoch; it changes only when that room's log
  restarts and, for every room, when the connection changes to another
  account and with a new session. It travels on `Unread` and on
  `RoomView`, the view whose message ids the UI reads from; the UI reads
  a room only when the two agree. A Read made at another epoch, or as
  another account, is dropped without a word, and the room is read again
  once the view and the `Unread` agree. An edited mention drawn (N99) is
  held to the same: `ReadEdited` carries the view's epoch, sent only
  when it is the `Unread`'s, and the session drops one at another epoch
  or at 0 (2026-12-26). A mark made as another account is dropped, one
  room or all; a one-room mark made at another epoch is dropped when the
  room has a read state (one just restarted and not settled marks
  nothing, `nothing unread`), and `/read all` names no epoch. For a
  dropped mark the status bar says to mark again. A settle, a join, a
  leave and rejoin, an eviction, a reconnect as the same user_id, a
  same-account change of user_id (N70) and the loss of `history` keep
  it. Interim: a tokenless guest gets a new user_id at each reconnect
  (N4's observation), which counts as another account, so every room's
  epoch changes then, and a `/read` made across it says `not marked: the
  room changed; mark it again`, though the room did not change (found by
  the spec review of the fix; `TestN3_GuestReconnectIsAnotherAccount`).
  Tests: the Tracker row's.
- Only a frame on the current connection counts (M2.1b): a `latest_log_id`
  kept from an earlier connection may lie below `C`, which live records
  moved since. `tail` prints `the server's history for this room
  restarted; printing from now` (the user's choice, 2026-12-02) and starts
  the room at its head (N63).
- Slice M3.8a1: the read cursor the server sent (§4.6) goes with the old
  log, and one that comes before `R` has started again is dropped, since
  it may be the old log's (`TestServerCursorStates`,
  `TestServerCursorJoinedRestart`).
- Known limit: the reset keeps the room record's `log_id`, so after a real
  log change a room record with a lower `log_id` (title, topic) is refused
  until the new log passes the old one. From the M0 store; revisit if N3
  is answered "yes".
- With `tail --resume` (M2.1c) a saved C0 keeps this check working across
  runs: a head below C0 restarts the room. A log that restarted with a head
  at or above C0 is not detectable; with `log_id` as commit time (§2.1)
  its records lie above C0 unless the server's clock went back, so nothing
  it kept is skipped.

### N4. How long a server remembers a request `id` (§1.2)

A retry keeps its `id`, also across reconnects, and servers SHOULD
deduplicate. The memory is implementation-defined, and a server may not
deduplicate at all. A client cannot tell whether a retried `message` creation
will post twice. (apron-server-go deduplicates, but forgets across a restart.)

- Question: can a server advertise that it deduplicates, or for how long?
- A second proposal (added 2026-12-08, M2.3b1): the message record could
  carry the request `id` of the post that made it, or a nonce the client
  chooses, visible at least to its sender. A client could then find a
  duplicate in history or live and hide it, without depending on the
  server's memory of the `id`: a post would be idempotent from the
  client's side. Today nothing in the record (§3.5) ties it to a request,
  and matching by text would hide a real repeat.
- Interim (owner's decision 4; protocol review M2): **every** write that was
  written to a socket and got no result is retried with the same `id` only
  when the next sign-in, as the same `user_id`, is within 60 s of the write,
  and after the room has recovered. Later, the user decides. This includes the
  writes that the first design called idempotent (`reactions`, saves,
  `room_set`, `me {name}`, join, leave): a server that forgot the `id` would
  execute a stale complete state over a newer one. A write that was never
  written is sent whenever the connection returns. Design §5.4. Changed
  2026-12-08 (the M2.3 slice review): `status` (mutes, pause, idle) and
  `me {status}` are never in the outbox, never queued or retried (design
  §5.4).
- Added after the verification: before a write that sets state is sent or
  sent again, the client compares the intended state with the current record.
  If it already holds (the server ran the write and only the result was
  lost), the entry is done and nothing is sent. So a lost result is not
  reported as a conflict, and the retry does not depend on the server's
  memory of the `id`.
- A write that never has a row (a command with no room, a name write, a
  join, a leave, a room change) stalled at 30 s with the server heard
  since its write is dropped then instead of kept for this retry
  (fix-stalled-command-no-row, `TestN4_StalledRowlessResentAfterDrop`
  pins the kept case: nothing heard).

### N5. Eviction when the lower bound advances but the client's next position is still available (§4.3.3, §4.3.5)

§4.3.5 requires clearing a room only when the effective lower bound is past
the next position that the client needs. The shared fixtures' recovery profile
also drops stored messages whose snapshot `log_id` is below a grown bound, in
every case. The spec does not say whether a client may keep showing records
that the server has discarded.

- Interim: follow the fixtures. When the bound grows, drop the room's messages
  whose winning snapshot is below it, and drop buffered and newly received
  message and reaction records below it. A message with an old `message_id`
  whose winning snapshot is at or above the bound stays **and is shown**
  (`history.json`, `floor-advances-with-old-message-id-retained`). Design
  §4.4, §6.3, §6.4 step 6.
- Also: a move snapshot is in the logs of two rooms (§4.3.1). The profile
  filters by the recovering room's F; apron-tui uses the F of the
  record's `room_id` (the room the message moved into). A move below that
  floor is discarded there, but still supersedes the older snapshot in the
  room it left, so no ghost stays there. `TestMoveBelowDestinationFloorNoGhost`.

### N6. Finding the default room without `rooms` (§3.4, §3.5.1, §4.3)

Without capability `rooms`, a client learns a `room_id` only from a message.
With `history` but no `rooms`, it cannot ask for a room's history until a
message arrives. A `history` request without `room_id` reads "every room whose
deliveries the connection receives", which would reveal the rooms, but servers
may reply `unsupported`.

- Mostly answered (protocol review): §4.3 says servers SHOULD support
  `history` without `room_id`, and §3.4 says the room is learned from
  messages. What stays open is only whether apron-go/11 supports it.
- Question: is a `history` request without `room_id` the intended way to find
  the default room and its recent messages?
- Interim: on a server with `history` and without `rooms`, send one `history
  {limit}` without `room_id` after sign-in. Use its records and `room_id`s if
  it succeeds. On `unsupported`, wait for the first live message. To be checked
  against apron-go/11 in M2. Design §6.7.
- M2.1d1 (2026-12-02): the request is sent after each sign-in, and when
  `history` appears on a server without `rooms`. Its rooms are reported as
  listed; they stay direct (nothing recovers them), and after a reconnect
  each gets the "no history" row. The interactive client applies the page
  and shows its messages as the newest page; `tail` applies only its room
  records and prints from now (N63): a message snapshot it held unprinted
  would keep a later recovery (when `rooms` appears, N19) from printing it.
  The page's bound raises no room's floor (N72). An error
  or no reply leaves the rooms to their messages. Resuming a known room
  after a reconnect on such a server (`history {room_id, after}`, Design
  §6.7) is in docs/BACKLOG.md: no server without `rooms` is known (the
  user's choice, 2026-12-02).
- Fix room-change-draft (2026-12-15): text typed in the placeholder pane
  and not sent goes with the view to the first room learned, with its
  cursor, as the posts and the input history do
  (`TestN6_RoomlessDraftMovesToFirstRoom`). A draft can already be
  parked in that room, when a sign-out cleared its server's rooms and
  made the placeholder current. Then the two are joined: the parked
  draft, a line break, then the placeholder text, the cursor at the end;
  past the input's limit the end is cut with the usual notice (the
  user's answer, 2026-12-15; `TestN6_ParkedAndRoomlessDraftsJoined`).
- M4.1d1 (2026-12-30): the placeholder's text takes its undo steps with
  it, also when it was typed and emptied again. Two drafts joined start
  none, and where a draft already waits in the room the emptied text's
  steps go (`TestN6_RoomlessDraftUndoSteps`).
- M2.3e (2026-12-09): the input history keeps a post sent before any
  `room_id` is known under the server's room-less key; when rooms are
  first learned (from a message, or from this probe's listing, even
  several at once), each account's room-less entries move to the room the
  view moves to as the placeholder pane goes, the first in the sidebar,
  where those posts went, merged with its own (Design §8.3; the user's
  choice). Tests: `TestN6_RoomlessHistoryMovesToFirstRoom`,
  `TestN6_RoomlessHistoryMovesOnProbe`.
- The session keeps the sidebar's rooms and sends them as a RoomList
  (refactor/roomlist-snapshot, 2026-12-17): the probe's partial listing
  adds the rooms it names and keeps the others, and reaches the
  RoomList before the listing is reported. Tests:
  `TestN6_PartialListingAddsRooms`, `TestN6_ProbeRoomsReachRoomList`.
- Fix probe-read-limit-loop (2026-12-18): a close on a frame above the
  read limit with the probe pending, or after it timed out on that
  connection with its reply not yet come, halves the probe's limit
  for the next one, 200 down to `MinPageLimit` (the rule of N13); a close at
  `MinPageLimit` gives the probe up until the process ends, the rooms
  then coming from their messages as after `unsupported`. Neither resets
  on a sign-in, another account or `history` coming back. The page is
  validated against the limit it was sent with; `store.ValidatePage`
  checks no record count, so a page with more records than the limit is
  not refused (the brief's F3 said it was; the user, 2026-12-18: the
  brief is corrected, and no count check is added here). A timed-out
  probe's late reply within the read limit is
  dropped and ends the suspicion. A probe dropped when `rooms` appears or
  `history` goes, pending or timed out, is not halved. Tests:
  `TestN6_OversizedProbeHalvesThenGivesUp`,
  `TestN6_HalvedProbePageApplies`, `TestN6_OtherCloseKeepsProbeLimit`,
  `TestN6_GivenUpProbeNotSentWhenHistoryReturns`,
  `TestN6_TimedOutProbeOversizedHalves`,
  `TestN6_ProbeHalvingAndGiveUpLogged`,
  `TestN6_IdentityChangeKeepsProbeLimit`, `TestN6_DroppedProbeNotHalved`,
  `TestN6_HalvedProbeKeepsLimitAfterSuccess`,
  `TestN6_TimedOutProbeSmallReplyNotHalved`,
  `TestN6_TimedOutThenDroppedProbeNotHalved`.
- Fix ui-rooms-learned-cap (2026-12-19): a room learned without a full
  listing, from a message or from the probe's page, gets a sidebar row
  only while the rows are fewer than the store's room limit
  (`Limits.Rooms`, 5,000 by default; design §4.6), every row counted.
  Past it the room's messages are still delivered (§3.4) and applied to
  the store, but the room is not shown in the sidebar, and the first
  refusal is logged once until a sign-out. The probe's partial listing
  names only the rooms kept (a page naming more rooms than the limit: a
  hostile or broken server), and `tail --room` resolves a title among
  them. A full listing past the limit is another matter: its
  `RoomsListed` names every joined room, and `tail --room` finds its title
  among all of them and watches the room it picks, so the room gets a row
  and a recovery (fix joined-rooms-cap; design
  §4.6). Live without a listing (N62), the rows of
  the earlier listing count too. Tests: `TestN6_ProbePastRoomLimit`,
  `TestN62_LearnedCapCountsListedRows`.

### N7. No way to tell an edit from other later snapshots (§2.2, §4.4, §4.8.3, §4.8.5)

`log_id != message_id` marks every snapshot after the creation. That includes
edits, but also a finished upload, live text that started or ended, a move,
and a redaction. A client that shows "(edited)" for all of them marks every
streamed reply and every attachment as edited.

- Question: should a snapshot say why it exists, or is "(edited)" meant for
  any later snapshot?
- Interim: show "(edited)" when `log_id != message_id`, except when
  (a) the snapshot has `prev_room_id` and the client knows no other change
  (shown as "moved"), (b) the message carries an `upload`, `append`, or
  `terminal` embed, or the client saw an earlier snapshot of it that did. A
  streamed reply loaded from history after it ended will still show "(edited)".
  Design §4.4.
- Added with M1.1b: a moved snapshot whose text or format differs from the
  known one is an edit, not a move. Clients show the classes as
  `(edited)`, `(moved)`, or nothing (an updated live embed).
- `tail` (M1.1c) prints every change, so it marks the classes `(edited)`,
  `(moved from #room)`, and `(updated)`. Test: `TestTailMarkers`.
- Code: `internal/client/classify.go`. Test: `TestN7_ClassifyLaterSnapshots`.
- The message pane (M2.2d) holds only the winning snapshot, so it marks
  "(edited)" by the same rule without a predecessor (`client.Edited`).
  Where `tail`, which saw both snapshots, prints otherwise:
  - a moved message whose text also changed, and a message edited and
    then moved: no "(edited)" in the pane, as the latest snapshot carries
    `prev_room_id`;
  - an edit that removed a live embed: "(edited)" in the pane, "(updated)"
    in `tail`.

  Test: `TestN7_PaneEditedAlone`.
- To observe on apron-go/11 and the demo: does a later edit of a moved
  message still carry `prev_room_id`? §4.3.1 reads as no (the previous
  record is then in the same room), §3.5's "only after a move" can be
  read as sticky. If it is sticky, the pane never marks an edit of a
  moved message.

### N8. A default port in the server's origin (§4.12.1)

Narrowed after the protocol review. The first version said that a `ws://`
address on a host that is not loopback has no defined origin. That was wrong:
§4.12.1 says the origin "is `https://` plus the host and any port of its
address", for every address, and only a loopback `ws://` address gets
`http://`. What is not stated is whether a default port that is written in the
address (`wss://chat.example:443/ws`) appears in the origin.

- Interim: normalize the address first (§1; RFC 3986 §6.2.3 removes a default
  port), so the origin of `wss://chat.example:443/ws` is `https://chat.example`.
  A `ws://` address on another host, which the client dials only after the
  user's yes or with `--insecure` (N79), has the origin `https://host[:port]`, as the spec says; the
  first design refused the sign-in page there. Design §7.3.
- Code: `auth.Origin` (`internal/auth/oauth.go`), which normalizes the
  address first. Test: `TestN8_OriginDropsDefaultPort`.
- A further case, insecure connections only (N79): a `ws://` address on another host
  names port 80 by default, yet its origin is `https://host`, which means
  443. And `ws://host:443` has the origin `https://host`, its default port
  dropped once the scheme is `https`. §4.12.1 does not say which `resource`
  the server expects for these; the interim choice stands.

### N10. No request ends a session (§3.2.1)

The spec has no sign-out. Deleting the local token leaves it valid on the
server. apron-server-go has its own `account.sign_out`, which is not in the
spec or in an extension under `protocol/extensions/`.

- Interim (owner's decision 10): `logout` deletes the local token and local
  state only, and says that the server was not told and that the token stays
  valid there (an apron-go device token never expires; M1.3 corrected the
  earlier "until it expires"). Design §7.5. It says so when it removed an
  account file with a token, or one it could not read as this address's;
  for a guest account without a token it says no token was stored, and
  nothing about the server; for state with no account file (N68's
  `tail --token-stdin --resume`) it says no account or token was stored.
  Forced past a running sign-in, which may have saved a token, it says the
  token lines whatever the account file held, or with none. When the account
  file can't be removed, it prints the error alone, forced or not.
- Code: `cmd/apron-tui/logout.go`. Tests: `TestN10_LogoutIsLocalOnly`,
  `TestLogoutStateWithoutAccount`, `TestLogoutUnreadableAccount`,
  `TestLogoutAccountGoneStateStays`, `TestLogoutAccountListUnwritable`,
  `TestLogoutForcedPastSignInStateOnly`, `TestN10_LogoutGuestWithoutToken`,
  `TestN10_LogoutGuestCases`.

### N11. Token rotation with several processes of one client (§3.2.1, §5.2)

A server may rotate the token in the result of any `auth`, may reject the
replaced token, and may treat a replaced token that comes back as stolen
(§5.2). §5.2 mentions "a short grace period" for several connections of one
client, without a length. `tail`, `pipe`, and the UI can sign in at the same
time, and a long-running process may reconnect hours later.

- Question: does a client that reads the newest token before each `auth` stay
  inside what servers expect, and does apron-go/11 rotate at all?
- Observed on a local apron-go/10 (aprond at its last v10 commit),
  2026-12-02: a token sign-in does not rotate; its result carries the token
  it was given, and the client no longer calls that a new token
  (`TestN49_EphemeralSameTokenNoWarning`). A passkey sign-in on a
  connection already signed in with a token does replace it: the old
  token's session ends ("Session expired; sign in again" afterwards), and
  the result carries a new token (N59). A client that does not store that
  token at once can lose the account's only stored token.
- Interim (owner's decision 5; security review M5): never keep a token in
  memory across connections. A separate lock file per address is held across
  the whole round trip: read the token, send `auth`, receive the result, save
  the new token. A token given for one run (`--token`, `APRON_TOKEN`,
  `--guest`) is never written unless `--save`. Design §7.6.
- Code: `internal/auth/store.go` (`Credentials`, `Held`),
  `internal/client/signin.go` (`signIn`, `granted`, `authResult`). Test:
  `TestN11_ConcurrentSignInsRotateNewestStored` (two sessions against a
  server that rotates on every sign-in and denies a replaced token: both
  sign in, and the newest token is stored). The two sessions run in one
  process with separate stores; `flock` locks are per open file, so that is
  the same as two processes.
- The lock wait (30 s) equals the `auth` reply timeout, so a waiter can give
  up at the moment the holder does. It then fails like any other sign-in.

### N12. A thread has no link to a message (§4.2, §4.4)

A thread is a room with `parent_room_id`. Nothing connects it to the message
it grew from, so "open the thread of this message" has no protocol meaning.
The spec's own example moves a reply into a thread with a save.

- Question: is there a convention for a thread that starts from a message?
- Interim: `t` on a message creates a thread in the message's room (from
  a thread, beside it, N80), with the title prefilled from the message's
  first line. It does not move the message. Design §8.6. Built in slice
  M3.7a2; a second `t` on the same message makes another thread.
- Interim: the thread's first post is the link, as the web client's
  (apron-web): the new thread opens with its input replying to the message
  (`reply_to` across rooms, §3.5.4), and nothing is posted by itself.
  aprond takes it, and refuses it where fewer people can see the message
  than the thread (`A reply cannot quote a message that fewer people can
  see`, read in its code). Built in slice M3.7a4 (`docs/briefs/M3.7a4.md`).
  The link goes to the room the create's result names (`room_id`, §4.2.4),
  as the switch to it does: a server that named a room already there would
  get the reply into that room's empty input, where the bar shows it and
  `Esc` drops it.

### N13. History pages and the 256 KiB frame size (§1, §4.3.2)

Implementations SHOULD accept frames up to 256 KiB. A `history` result is one
frame, and `limit` counts changes, not bytes. The spec does not say that a
server keeps a page under the frame size, or how a client learns that a page
was too large (the WebSocket library closes the connection).

- Interim until 2026-12-15 (superseded by "Changed" below): read limit
  1 MiB. When the connection closes for an oversized frame
  while a `history` request is pending, the next request for that room uses
  half the `limit`, down to 10. If it still fails at 10, a single record is
  larger than the read limit: the room is marked failed, and the position is
  not requested again on its own (otherwise the client would reconnect in a
  loop). Design §6.5.
- Until 2026-12-15, implemented (M2.1d2): the close does not say which reply was
  too large, so every `history` request pending at the close halves its room's
  limit. The smaller limit stays for the room's next requests, across
  reconnects, until a recovery of the room completes; then it is 200 again. A
  room that fails at 10 stays failed across reconnects and buffers nothing; only
  the retry key asks again (at 10). Halving goes 200, 100, 50, 25, 12, 10: six
  connections before the room fails.
- Until 2026-12-15, review fix (M2.1d2): with several requests pending, an
  innocent room could reach 10 and be marked. A room at 10 now recovers alone
  (it waits for the running rooms; the others wait for it), and is marked only
  when its request was the only one pending at the close. The failure is
  reported at once, also when the room had failed before for another reason.
  Cost: one room at 10 holds the other rooms back for its whole catch-up; they
  buffer meanwhile. An oversized frame that is not a `history` reply (a
  `room_update`) still halves every pending request.
- Until 2026-12-15, M2.4a1, page loads (B7, Design §6.5): a close on an
  oversized frame while a page load is pending halves the room's limit for page
  loads, down to 10, and holds the load until the room is live. The halved limit
  stays for the room until the process ends: a page that applies, a reconnect, a
  reset of the room, leaving it or another account does not take it back to 200
  (the user, 2026-12-10). At 10, with its request the only one pending, the load
  failed with `a history record is too large for this client` and is not sent
  again until it is asked; step 7 does not run for the room until a load of it
  applies. The page-load limit is the room's own (`loadLimits`), apart from its
  recovery's. Review fix: a page load at 10 runs alone, as a recovery at 10
  does, and while either runs alone no other page load is sent; a recovery at 10
  also waits for the page loads in flight.
- Changed (the M2 design review, decision 5, 2026-12-15;
  docs/reviews/design-m2.md D-m2): the read limit is 16 MiB, a size a real
  page fits, so a halving is rare. On a Mac a 16 MiB page decodes and
  applies in 34 ms with a peak heap of about 80 MiB
  (`BenchmarkLargePage`); the Pi measurement that picks 8 or 16 MiB waits
  for M5 (docs/PLAN.md, Next). One limit per room, for its recoveries
  and its page loads, halved by a close on an oversized frame while any
  request of the room is pending, kept until the process ends (a completed
  recovery no longer takes it back to 200). Nothing runs alone: a request
  already at 10 when such a close comes fails with the too-large reason,
  also when other requests were pending, so an innocent room can fail with
  it; a retry asks again at 10. Replaces the run-alone rule,
  the second limit for page loads and the "only one pending" condition
  above. At 10 the close no longer shows that the room's own record is
  too large: its reply or another request's may have been.
- Accepted costs (the user, 2026-12-15, at the PR's reviews): this bends
  §4.3.5's "clients recover each room that they show independently".
  `tail` has no retry key, so a room failed this way, an innocent one too,
  is not caught up again in that run (it prints `not retried in this
  run`; its live messages still print). With the limit kept for the run,
  a room reaches 10 over any five such closes, not five in a row. The page
  cap counts pages (decision 3), so a catch-up at a halved limit reaches
  fewer records before its gap (at 10: 200 in the room in view, 50 in
  another), and in `tail` (no cap) takes more requests, which brings
  N65's fourth `retry_after` in a row closer. All of it needs a server
  that sends pages above 16 MiB.
- Tests: `TestN13_OversizedPageHalvesLimit`,
  `TestN13_MinLimitFailsWithOthersPending`, `TestN13_OneLimitPerRoom`,
  `TestN13_ReportedAfterEarlierFailure`, `TestN13_RetryWaitsForListing`,
  `TestN13_PageLoadHalves`, `TestN13_PageLoadAtMinFailsWithOthersPending`,
  `TestN13_HalvedLimitCapsCatchUp`, `TestN13_WatchedAtMinGoesFirst`,
  `TestN13_LoadHalvingReachesRecovery`.
- Observed (M2.1d2 hand check, 2026-12-02): a local apron-go/11
  (apron-server-go `3b08304`) does not keep a page under the frame size.
  `history {limit: 200}` over 250 messages of 8 KB each came back as one
  frame of about 1.6 MiB; the connection closed on the read limit, the
  next request asked for 100, and the catch-up printed every record once.
- Observed (the read-limit hand check, 2026-12-15, same aprond): a forward
  page over 250 messages of 100 KB came back as 41 records, `more: true`,
  in a frame of 4.1 MB: this aprond ended the page once it passed about
  4 MB, so at 16 MiB its pages need no halving. One page of one server
  build; §4.3.2 lets a server return fewer records than `limit` but
  promises no byte bound. The old 1 MiB build reconnected five
  times and fell to `limit: 10` on the same room; both printed all 500
  messages once.
- Fix probe-read-limit-loop (2026-12-18): the probe of N6 follows the same
  rule: it halves its limit after a close on an oversized frame, down to
  10, and is given up after a close at 10, both until the process ends.
- Fix probe-read-limit-loop, room requests (2026-12-18, the user): a
  recovery's or a page load's `history` request with no reply within
  `ReadTimeout` stays a suspect on its connection, as the probe's does,
  until its reply or the close: a close on an oversized frame then
  halves the room's limit by the same rule, and at 10 marks the room
  too large (a recovery's, reported once with the too-large reason) or
  sets the page load's too-large mark. Its late reply within the read
  limit ends the suspicion and is dropped. At most 64 such requests are
  kept per connection, the oldest forgotten; they go with the
  connection. A request forgotten for another reason (room untracked,
  reset or left, another account) is no suspect. A success clears it
  (the user, 2026-12-18): a recovery of the room that completes on the
  connection after a history reply of its own clears the room's
  timed-out recovery requests, and a page that applies clears the
  timed-out page-load requests of the same row and side: the retry
  for the same page fitted, so the old request was not the oversized
  reply, and a close later, on a frame from anywhere, does not blame
  it. A completion with no reply (a head at C) and a page of another
  row clear nothing. A held load whose request timed out while its
  room was not live fails with the too-large reason at 10, as a sent
  one does. Tests:
  `TestN13_TimedOutRecoveryOversizedHalves`,
  `TestN13_TimedOutPageLoadOversizedHalves`,
  `TestN13_TimedOutRequestSmallReplyNotHalved`,
  `TestN13_TimedOutRecoveryAtMinFailsTooLarge`,
  `TestN13_TimedOutPageLoadAtMinFailsTooLarge`,
  `TestN13_TimedOutRequestsBounded`, `TestN13_ForgottenRequestNotSuspect`,
  `TestN13_CompletedRecoveryClearsTimedOutSuspect`,
  `TestN13_AppliedPageLoadClearsTimedOutSuspect`,
  `TestN13_OtherRowFailureKeepsReason`,
  `TestN13_HeldLoadTimedOutAtMinFails`,
  `TestN13_PendingAndTimedOutReportOnce`,
  `TestN13_TimedOutThenPendingHalvesOnce`,
  `TestN13_EvictedRequestNotSuspect`,
  `TestN13_OtherDropsClearSuspects`,
  `TestN13_OtherRowPageKeepsTimedOutLoadSuspect`,
  `TestN13_CompletionWithoutReplyKeepsSuspect`.
- Fix sidebar-row-marks (2026-12-24): the sidebar row of a room held back
  at 10 is ready and failed, with no `…`, also when the room is tracked
  again after a server frame without `history`
  (`TestN13_HeldRoomTrackedAgainIsFailed`).
  The failed mark comes before the report of the failure
  (`TestN13_FailedMarkBeforeTooLargeReport`).

### N15. Buffered records at or below H (§4.3.5)

Step 2 says "keep only the buffered records above H". Applying a buffered
record at or below H is harmless under the replay rule, so the reason for the
rule is unclear. It matters only after a room is cleared for a moved bound,
where a buffered record below the bound should not come back.

- The protocol review reads this as an optimization that is equivalent under
  §2.3, not an ambiguity. Kept open only for the cleared-room case.
- Interim until M2.1d2: drop buffered message and reaction records below
  the bound (the fixture profile: "keep buffered records at or above F"),
  then apply the rest of the buffer, also records at or below H.
- Found in the M2.1d2 spec review: once the session evicts after each frame
  (Design §4.6), applying them is no longer harmless. A page brings the
  record, eviction trims it, and the buffered copy applies again at
  completion: delivered twice (`tail` prints it twice), and held below
  every segment. The spec's rule prevents that.
- Interim since M2.1d2: at completion, buffered message and reaction
  records at or below H are dropped too (step 2 as written). A recovery
  that fails still applies its whole buffer, since no page covered those
  records. Design §6.3, §6.4 step 5. Tests:
  `TestN15_BufferedAtOrBelowHNotRedelivered`,
  `TestN15_BufferedBelowFloorDropped`.

### N17. Where a transient notice sits among messages (§3.5.3, A.1)

A notice without `message_id` has no `log_id` and no time.

- Interim: show it after the newest message that the room showed when it
  arrived, in arrival order, for the session only. A notice without `room_id`
  goes to a per-server notice log and the status bar. Design §4.6.
- `tail` (M1.1c) prints a notice with the time it arrived, since it has no
  `log_id` to take a time from (§2.1). One that waited while the output
  was paused has the time `tail` handled it, when the output went on
  (D§8.12). A notice without `room_id` prints also under a `#room` filter.
- The message pane (M2.2d2): a notice sorts after the newest message the
  pane held of its room when it came, or at the time it came (as a
  `log_id`, §2.1) when that is later; in arrival order, for the session
  only. A room's newest message may not be held (a room not in view, or
  before its first page), so the time keeps a notice from sorting above
  history loaded later. A clock that is off from the server's moves it
  by that much. Found by the M2.2d2 code and spec reviews. A room-less
  notice goes to the server log (M2.4e2): N89.
- Selection mode (M2.2d3): since a notice sits by the client's clock, a
  message that comes after it can sort above it when that clock is ahead
  of the server's. The `↓ N newer messages` row counts the items below the
  view that have not been in view, where "been in view" is by message_id
  for messages and by arrival for notices, not by sort position, so such a
  message still counts.
- M2.2h2: while an editor has the terminal, a session's events wait in
  the relay (`internal/client/relay.go`), and a notice is placed when the UI
  takes it on return, after the messages that came meanwhile, not at
  the time it came (the spec review). Kept: an edit is short, and
  stamping each event's arrival is left for when it matters.
- Tests: `TestN17_NoticePlacement`,
  `TestN17_NewerCountsMessageAboveNotice`,
  `TestN17_TailHeldNoticeShowsTimeHandled`.

### N18. Does the result of a deduplicated request repeat `write_url`? (§1.2, §4.8.3)

"The result of a duplicate shows the current state" (§1.2). The result of a
`message` that creates an `upload`, `append`, or `terminal` embed carries
`write_url`, "for the sender only" (§4.8.3), and `write_url` "expires if it is
not used". If the connection drops between the request and its result, a
client retries with the same `id`. The spec does not say whether the repeated
result carries `write_url` again. Without it the sender cannot write, and the
embed expires.

- Question: does a deduplicated result repeat `write_url` while the write has
  not started?
- Interim: `pipe` retries with the same `id`. If the result has no
  `write_url`: with capability `edit`, delete the message and post it again as
  a new operation; without, stop with an error. Design §8.12.
  `/upload` and `send` (2026-12-06) do not delete and post again, so that a
  caption is not posted twice: such an upload has failed. No save leaves the
  write-less embed out (the user, 2026-12-30): the server drops it in time,
  and a message left with no text and no file is deleted at once, the write
  never having started (built, M4.2a8; `TestN106_EmptiedMessageDeleted`,
  case `no write_url`). `/upload` shows a failure row. Design §8.7, steps 8
  and 9.
- The user, 2026-12-29: trying a failed upload again always posts the file as
  a new message, so a retry does that here too, and the save that adds a
  new `upload` (N108), the interim until then, is not built (Design §8.7,
  step 8; built in slice M4.2a9, `docs/briefs/M4.2a9.md`:
  `TestN108_TryAgainIsNewMessage`).
- Built (slice M4.2a2): a result with no `upload` embed, or one with no
  `write_url`, as a repeated one may be, ends the upload as failed
  (`safeget.ErrNoWriteURL`), with nothing dialed; the first result to come
  takes the file. The words for it (slice M4.2a4): `<name> was not sent:
  <reason>` in a red row, and in the status bar when Design §8.7, step 6,
  says so (slice M4.2a7), the reason the error's own words
  (`TestN106_UploadWriteFails`).
- Built (slice M4.2b2, `docs/briefs/M4.2b2.md`): in a message with several
  files the result's `upload` embeds are the files', in order (§4.8.3, "in
  request order"). With another count of them every file ends as failed,
  nothing dialed, so that none lands under another's name; with the right
  count, one without a `write_url` ends so alone (the user, 2026-12-31). A
  message with one file takes the first address.
- Observed: aprond at `b9ca7aa` gives the addresses in the request's order:
  each of three different files is served under its own title
  (`TestIntegrationSeveralFiles`, `-tags integration`, 2026-12-31). To
  observe: the demo.
- One address for two files (slice M4.2b2): §4.8.3 does not say that the
  `write_url`s of one result differ, and a file written to another's address
  could show under that one's title. Interim (the user, 2026-12-31): in a
  message with several files, two `upload` embeds with the same `write_url`
  count as a wrong number of addresses, so every file ends as failed, nothing
  dialed. Embeds without a `write_url` share none. Addresses are compared by
  path and query, so a server that maps two different paths to one file can't
  be told (`TestN18_SeveralFilesAddresses`, the cases `the same`).
- Tests: `TestN18_UploadWithoutWriteURL`, `TestN18_SeveralFilesAddresses`
  (`internal/client`), `TestIntegrationSeveralFiles` (`-tags integration`).

### N19. Can a later `server` frame add or remove capabilities? (§3.1, §3.2.2)

§3.1 says the server MAY send a new `server` frame, "such as after a sign-in",
and that each one fully replaces the previous one. §3.2.2 puts the
notifications of a sign-in after the `auth` result. So a server may greet with
`["command"]` and list `rooms` and `history` only after sign-in, and a client
that chose its path at the `auth` result would never list rooms. The spec
allows this; it is a design matter, not an ambiguity. What is unknown is
whether any server does it.

- Question: does apron-go/11 (or the demo) send a `server` frame with other
  capabilities after `auth`? To be checked in M1.
- Interim: compare the capability set of every `server` frame with the
  previous one and act on the difference: list and recover when `rooms` or
  `history` appears, fall back and keep what is shown when one disappears.
  Design §5.6.
- Observed (M1.1b, 2026-12-01): after a guest sign-in, neither the demo
  (`apron-cloudflare-demo/11`) nor apron-go/11 (apron-server-go `3b08304`)
  sent a second `server` frame. The demo lists `guest` only in `signup`.
  The friend's server (apron-go/11) is still to check.
- What such a server sends of `status` after the `auth` result, before the
  frame that first lists `status`, is held until that frame: N159 (c).
- M1.1b implements the `rooms`-appears row of Design §5.6 (list once signed
  in); the `history` rows arrive with recovery in M2.1.
  Test: `TestN19_LaterServerFrameAddsRooms`.
- M2.1d1 implements every row of Design §5.6. `history` appearing lists
  again at once; a listing in flight is not applied (N73). A live room whose
  listed head is past `C` recovers. `rooms` appearing drops a probe in
  flight (N6). Limit: when `rooms` appears after the connection went live
  without it, `tail` has already said "no room list" for that connection,
  and each room has the "no history" row; the rooms then recover from
  their positions all the same. `history` going makes
  every room direct and applies the buffers. A frame before the `auth`
  result changes nothing yet: the result reads the latest frame.
- M2.4e3 (the server log, DESIGN §8.13) logs a changed capability set,
  compared when the connection goes live and on each frame while it is
  live, never on a frame before live: aprond's SERVER.md (apron-server-go
  `3b08304`) documents a reduced frame before sign-in and the whole frame
  after it on a server without guests, which is the second frame this
  entry asks about, not yet observed. A known limit (the M2.4e3 spec
  review, S1; the user, 2026-12-13): a server without `rooms` goes live
  at the `auth` result (§3.2.2), so if its frame before sign-in is
  reduced, the whole one comes while live, and each connection logs the
  difference: `added` on the first, `removed` at going live and `added`
  again on each reconnect. aprond's reduced frame keeps `rooms`, and its
  whole frame comes during the room listing, before live, so it logs
  nothing; a fix waits for a server that does this (docs/BACKLOG.md).
  Tests: `TestServerLogCapabilitiesChanged`,
  `TestN19_CapabilitiesNotComparedBeforeLive`,
  `TestN19_RoomlessReducedFrameLogsEachConnection`,
  `TestServerLogCapabilitiesComparedRaw`.
- Fix sidebar-row-marks (the user, 2026-12-24): on a server whose frame
  before sign-in lacks `history` and whose whole frame after it has it,
  every plain reconnect shows `…` for each room the session tracks, in
  place of its unread mark, until that room's recovery ends (by completing
  or failing); a room held back under N13 shows none. The first frame
  makes the rooms direct, and the listing tracks them again. Interim: keep
  it, since the `…` is true: the rooms are catching up. No known server
  does this: aprond's reduced frame keeps `history` (read from its code,
  not observed).
  Test: `TestN19_ReducedFirstFrameCatchesUpAgain`.

### N20. "It then starts again from that bound" (§4.3.5)

When the effective lower bound is past the position that the client needs,
"the client clears the state of the room. It then starts again from that
bound." Step 3 gives a client without a checkpoint two ways to start: `after:
history_log_id`, or the newest page with `before: H` and older pages on
demand. The shared fixtures (`history.json` `overtaken-checkpoint`,
`rebuild_from`) page forward from the bound.

- Question: after such a clear, must a client page forward from the bound, or
  may it load the newest page, with the bound as its floor?
- Interim: the interactive client loads the newest page, and older pages on
  demand, so that a room with a long retained history shows at once. `tail`
  (with or without `--resume`) pages forward from the bound, so it prints
  what the server kept. Design §6.4, §6.8. `TestN20_FloorPastCheckpoint`.

### N21. Who expands `@&role` into `body.mentions`? (A.3, §3.5.5)

A.3 says `@&role` in text is "a mention of each user in the room with the
role, each listed in `body.mentions` too". It does not say whether the sending
client lists them (it may not know every member: `members` can be truncated,
§4.2.2) or the server adds them.

- Question: is the sender's client expected to expand a role into
  `body.mentions`?
- Interim: no. `@&role` is sent as text and adds nothing to `mentions`. In
  received text it is shown as a role, never as a user. Design §8.8, §4.3.
  Built (M3.3a1, 2026-12-19): the `@` of `@&role` starts no token, so it is
  never matched as a user, not even when a member's `user_id` is the
  role's name, and the input draws it plain.
- Test: `TestN21_RoleSentAsText`.

### N22. Where is a `~server` notice shown when its room is not joined? (A.1)

A.1 says `room_id` "is where the message is shown", and that a server-wide
notice "reaches every user whether or not they joined" the room it refers to.
A client that shows only joined rooms has no pane for it.

- Interim (M2.4e2, brief `docs/briefs/M2.4e2.md`, B4; design §4.6): the
  record is applied to the store under its `room_id`. Its first install
  (`ChangeNew`) is logged as `~server: <text>` and goes to the status bar
  for a minute, as a notice without a room does (N89); an edit, move or
  delete of it logs nothing. It is not shown in the room in view: the
  server log replaces that local notice. A `~server` message in a room of
  the sidebar is unchanged. On a server without `rooms` its room is
  learned from the message (design §8.4), so it is a room of the sidebar,
  unless the sidebar holds the room limit already (design §4.6, N6): then
  it is an unlisted room, handled as above.
  Code: `internal/ui/notices.go` (`noticesMessage`).
- Until M2.4e2: the record was applied to the store, and was to show also
  in the per-server notice log and as a local notice in the room in view.
- Test: `TestN22_UnlistedServerNoticeLogged`.

### N23. Is `write_url` always on the server's origin? (§4.8.3, §4.8.5, §5.5)

§4.8.5 keeps live text URLs on the server's origin, and §5.5 says servers
"host or proxy" media themselves. For `write_url`, §4.8.3 says only that the
server allows a `PUT` "from any origin", which is about the page that writes,
not about where the URL points. A `write_url` on another host would let a
hostile server aim the upload of a user's local output at a host on the user's
network.

- Question: may `write_url` point to another origin, such as a separate upload
  host?
- Interim (owner's decision D3): `pipe` refuses a `write_url` that is not on
  the server's origin, and follows no redirects. The user can allow other
  origins per server (`write_origins` in the config; `--write-origin`
  for one run). A refusal names the origin and deletes the empty embed
  message. Design §9.7, §8.12. The same rule covers `/upload` and `send`
  (Design §8.7, §8.12): they publish local files.
- Built (slice M4.2a1): the write of a file refuses a `write_url` that is not
  on the server's origin, with nothing dialed, and follows no redirect.
  `write_origins` and `--write-origin` are M5's (the user, 2026-12-30). The
  deletion of the empty embed message is built (M4.2a8), for a message with no
  caption (`TestN106_EmptiedMessageDeleted`, case `another origin`).
- Observed: aprond at `b9ca7aa` gives a `write_url` on its own origin, and
  takes the write (`TestIntegrationUploadWrite`, 2026-12-29). To observe: the
  demo and apron-go/11.
- Code: `internal/safeget/put.go` (`writeTarget`).
- Tests: `TestN23_WriteOnlyToTheServersOwnOrigin`.

### N24. When is a backward history page invalid? (§4.3.2)

§4.3.2 defines the bounds and `more` for both directions but not what a
client does with a page that contradicts them. The shared fixtures' profile
(`tests/fixtures/wire/README.md`, "Failure") has one rule about bounds: a
`more: true` page "whose `last_log_id` is below `after` or not below H" fails
the recovery. The profile only pages forward (`{after, before: H}`). Read
without that context, the rule rejects every newest page `{before: H}` of a
room with more changes than `limit`: such a page has `last_log_id == H` and
`more: true`, correctly. (Design revision 2 made exactly this mistake.)

- Question: should the profile, or §4.3.2, say that the rule is for forward
  requests, and give one for backward requests?
- Interim: forward requests use the profile's rule, with the request's own
  `before` in place of H. Backward requests are invalid only when
  `last_log_id` is above the requested `before`. Both directions require both
  bounds or neither, `first_log_id <= last_log_id`, and bounds with
  `more: true`. Design §6.5.
- A forward page with `more: false` is not checked against `before`:
  coverage comes from the request's bounds, never from the page, and extra
  records are harmless under the replay rule
  (`TestN24_ForwardLastPagePastBeforeAccepted`).

### N25. Is a snapshot embedded in `reply_to` a message of its room's pane? (§3.5.3, §3.5.4)

Servers MAY send `reply_to` as a full snapshot, "and clients install it like
any other" (§3.5.4). With `history`, whether the target is shown is a matter
of what the client has loaded. Without `history`, a client shows what
arrived; an installed snapshot of an old message, which arrived only inside a
reply, would then appear as a row of its own, out of context, and could count
as unread.

- Question: does "install" mean only "keep as the latest state of that
  message", or also "show as a message of the room"?
- Interim: the first. A message is a row only once it was delivered as a
  record of its own (a `message` notification or a `history` record). An
  embedded snapshot still wins or loses under the replay rule, and is what a
  reply quote shows. Design §4.4. So a tap on a reply's quote (slice
  M2.4g) goes to the target only when it is a row of the pane: when the
  target is held only as an embedded snapshot, or is in another room
  (§3.5.4: it MAY be), the tap selects the reply, asks for no page and
  says `quoted message not loaded`, as for a target never loaded. Since
  slice M3.7a4 a target held, not deleted, in another room that is held
  says `quoted message is in <room>` instead, the sidebar's full name.
- Tests: `TestN25_EmbeddedSnapshotIsNotDelivered` (store),
  `TestN25_EmbeddedSnapshotIsNotARow` (pane rows),
  `TestN25_QuoteTapOnSnapshotSelectsReply` and
  `TestN25_QuoteTapOtherRoomSaysWhich` (the quote tap). A link to such a
  message has no quote (M3.10m): `TestN25_HasRowAgreesWithView`,
  `TestN25_HasRow`.

### N26. May a client bound the counts of control functions in terminal output? (§4.8.6, §5.6)

§4.8.6 fixes the screen at 80×40 and says which control functions clients
SHOULD support; clients "ignore the control functions that they do not
support". It does not say whether a count larger than the screen may be
reduced. A client must bound them: `ESC[2147483646b` (REP) is 14 bytes and
would otherwise run for most of a minute in the emulator this client uses.
For cursor moves, erases, inserts, and scrolls, a count above the screen size
has no further effect, so reducing it is invisible. REP is the exception: on
a terminal that wraps, `ESC[200b` prints 200 characters over three lines.

- Question: is a client that limits every count to one screen (3200 cells)
  conforming, and would a limit of one line (80) for REP be?
- Interim: every numeric parameter saturates at 3200, the cells of the
  screen. On the visible screen that is the same as any larger count, also
  for REP; only scrollback can differ. REP is not limited to one line, which
  would be cheaper to render but would change what `ESC[200b` draws.
  `terminal.json` has no REP case. Design §9.4.

### N27. Frames that fit no shape of §1.1 (§1, §1.1)

§1.1 defines what a client sends and how a server treats a request method
without an `id` or a notification method with one ("A server MAY ignore the
`id` of a notification method"). It does not say what a client does with a
server frame that has both `method` and `id` (the server sends no requests,
§1.1 table), with `"id": null` (JSON-RPC 2.0's form of a reply that cannot
name its request, such as a `parse_error`), or with a reply whose `result` is
not an object.

- Question: should a client treat `method` + `id` as a notification, as the
  server-side rule does, or drop it? Is `"id": null` the same as no `id`?
- Interim: a frame with a `method` is a notification and its `id` is ignored
  (no reply is sent; `result` and `error` members beside it are ignored; an
  invalid one fails no request). `"id": null` reads as no `id`, so
  `{"id": null, "error": ...}` is a connection-level error. A `method` of
  `null` or `""` reads as absent too, so a server that always writes the
  member still gets its replies matched. A reply with both `result` and
  `error` is an error reply: the request did not surely succeed, and the
  code is kept. A reply without a `result` object or an `error`
  is invalid: it fails the request it names (if one is pending) instead of
  leaving it to time out, and is otherwise dropped. So does a reply that
  does not decode at all (a bad string or a duplicate name anywhere in it),
  when its top-level `id` can still be read. Implemented in
  `internal/proto` (`DecodeFrame`, `Conn`).

### N28. Non-canonical `log_id` strings (§2.1, §2.2)

§2.1 says a `log_id` is a "decimal string" made by
`str(max(unix_epoch_ms(), last_id + 1))`, compared as numbers. It does not
say whether `"0100"` is a valid `log_id`, or the same key as `"100"`. If both
parse to 100, two `message_id` strings alias one record, and a client that
writes the number back (a save, `reply_to`, history bounds) sends a string
the server never issued.

- Question: are leading zeros allowed in `log_id` and `message_id`?
- Interim: no. A leading zero (and `"0"`) is invalid, so a string and its
  number are one-to-one and `ParseLogID(s).String() == s`. The canonical
  form in §2.1 has none, and no fixture uses one.

### N29. Duplicate member names and invalid strings in frames (§1)

§1 says implementations MUST ignore unknown keys, but not what a client does
with a frame that repeats a member name or holds invalid UTF-8 (such as a
`\ud800` escape, which `JSON.stringify` emits for a lone surrogate in user
text). Rejecting the whole frame would lose a live record, and for a
`history` page every message on it, so one such message makes a room
unrecoverable.

- Question: is such a frame invalid, or are these values read leniently?
- Interim: a repeated envelope member (`method`, `id`, `params`, `result`,
  `error`) makes the frame invalid, so no two readers disagree on what it
  is. Below the envelope, a repeated name takes its last value, and invalid
  UTF-8 or a lone surrogate becomes U+FFFD when decoded into a string. Raw
  values (`params`, `ext`, embeds, the body members this client does not
  know, a repeated one twice) keep the original bytes, and a body that
  holds such a value there does not encode, so no edit or move is built
  from it. A room record
  with such a string is kept, not dropped: the store writes it out again
  with the same options, so an odd string is stored as U+FFFD (in its
  `ext` too, which is re-encoded, not kept byte for byte) and a repeated
  name below the top level is kept; records that differ only in which odd
  byte they held are the same record (N2)
  (`TestN29_RoomRecordWithOddStringIsKept`,
  `TestN29_OddRoomRecordWithoutLogID`).

### N30. What "the same name" means (§3.3.1, §5.3)

§3.3.1 and §5.3 say clients show `Name (@user_id)` when two known users
share a name, but not when two names are the same: byte equality lets
`Alice` and `Alice` followed by an escape sequence, a fifth combining mark,
or a Cyrillic `А` pass as different users, although they draw the same or
nearly the same.

- Question: is "the same name" byte equality, equality as displayed, or
  something coarser?
- Interim: equal under the collision key (`sanitize.Key`), which starts
  from what `sanitize.Ident` draws, so strings that draw the same always
  share a key, and then adds NFKD, case folding, and a confusables table.
  This is coarser than the spec asks; a false positive costs only a longer
  label. Design §4.3, §9.2.
- Interim, added with the width table (fix/width-table): without Unicode
  mode 2027 the view draws stand-ins (design §9.1), so a name of flags can
  draw as `ADMIN`. The key starts from the stand-in form for a terminal that
  measures each code point alone: flags fold to their letters, any other
  cluster of several code points (after NFC) to its first code point.
- Code: `internal/sanitize/key.go`.

### N31. Which form of an emoji that differs only in U+FE0F is shown (§4.7)

§4.7 says entries that differ only in U+FE0F are the same entry and are
compared without it, and that servers SHOULD store the fully-qualified form.
It does not say which form a client shows when sets hold both (`❤️` and `❤`),
as they can from a server that does not normalize.

- Question: should a client show the fully-qualified form, or the form a
  set used?
- Interim: the form in the earliest kept set that holds the entry (least
  `log_id`, the rule that orders the totals, N33; at an equal `log_id`, the
  smaller string; within one user's set, the first of the duplicates). So
  every client with the same sets shows the same form, whatever the
  arrival order. Choosing the fully-qualified form would need the emoji
  data tables.
- Code: `internal/store/reactions.go`.

### N32. A snapshot whose `log_id` is below its `message_id` (§2.2)

§2.2 says `log_id == message_id` marks the creation and later changes have
greater `log_id`s. It does not say what a client does with a snapshot that
breaks this.

- Interim: the snapshot is dropped as invalid, and logged. `Trim` relies on
  it: a message whose `message_id` is at or above `x` must have a winning
  snapshot at or above `x`. Reaction sets are not checked against their
  message's `message_id`.
- Test: `TestN32_SnapshotBelowMessageIDDropped`.

### N33. "The order in which they first appeared" (§4.7, §4.3.4)

§4.7 says reactions SHOULD keep the order in which they first appeared on
the message. A client cannot rebuild that order from compacted history
(§4.3.4 keeps only each user's last set), nor after it evicted sets; the
shared fixtures' projection sorts by code point instead.

- Question: is the order the server's to give (for example, in the
  folded record), or a client's best effort?
- Interim: an emoji's position is the least `log_id` among the kept sets
  that hold it. That is a function of the kept sets, so it is the same
  whatever the arrival order, after a compacted page, and after `Trim`. It
  differs from "first appeared" when the first user to react withdrew.
- Test: `TestReactionOrderByLeastLogID`.

### N34. Does the floor apply to embedded `reply_to` snapshots? (§3.5.4, §4.3.3)

The fixture profile drops page, buffered, and newly received message
records below the floor. §3.5.4 says clients install an embedded snapshot
like any other. With `history_log_id: null`, no quote of an older message
would ever show if the floor applied to embedded copies.

- Interim: the floor does not apply to embedded snapshots. They install by
  the replay rule and are quotes, not rows (N25). `Trim` drops them with
  the rest of a room's messages below its bound.
- Test: `TestN34_EmbeddedSnapshotBelowFloorInstalls`.

### N35. `member_count` and lists without it (§4.2, §4.2.1)

`member_count` is a delivery field ("a frame that omits a delivery field
does not change it"), but it exists only "when `members` is truncated". A
later frame with a complete `members` list and no `member_count` leaves a
stale count under the first reading. The spec also does not say what
`members: null` means, nor how memberships at or below a truncated list's
position apply to users cut from it.

- Interim: a `members` list without `member_count`, or with one that is no
  valid number, clears the count (the count describes the list it came with).
  `members: null` changes nothing.
  A truncated list is still stored as complete as of its position.
- The total of a room not joined, as the member list asks for it (slice
  M4.4a5): the larger of `member_count` and the distinct ids sent, less one
  for each id that is a second of an account and for each removed account,
  and never less than those held. A `member_count` that is no number counts
  as none. Test: `TestN35_MembersAsked`.
- The total of a joined room (slice M4.4a1, `docs/briefs/M4.4a1.md`, B9,
  B10) is the count that came with the list, moved by the memberships above
  the list's position: a join adds one, a leave takes one. Whether someone
  was in the room before them is told by the oldest record held of theirs:
  they were when the list names them, when that record is a leave, or when
  it has several entries, for such a record lists who is in the room
  (§4.3.3). A count that comes with no list, or a list with no position,
  already holds the memberships at or below the frame's `latest_log_id`, or
  all of them where it has none. The total is never less than what is held,
  and is what is held where no count is. A removed account counts as one
  that left, under its earlier `user_id`s too, and two IDs of one account
  count once. A private room named after its people says `+N more` by this
  total less the members held, you among them: the names, you and the number
  together are the total.
- Where the above may be wrong: a record with several entries may also be a
  fold of a history page's memberships (§4.2.2, §4.3.4: "the last membership
  of each user" of the slice), and a join in it may be later than the count.
  Nothing tells it from the record of §4.3.3 when every entry has `joined:
  true`. The total is then too low by one for each such person, until the
  next list. aprond keeps one record for each `log_id`, so it sends no fold.
- Question (upstream): can the record of §4.3.3, which lists every current
  member, be told from a folded one (§4.3.4)?
- A limit of the above: the client keeps only the oldest and the newest
  record of a user above a list's position, so a list that comes after
  several such records, and one below it, may count that user by the newest
  alone. A server sends a list before what is newer than it.
- The rooms and threads not joined: the count is the number of distinct
  valid `user_id`s in `members`, leaving out an account the server removed
  on this connection (N74), under its earlier `user_id`s too, as for a
  joined room, or `member_count` when larger (the size of a truncated
  list); a record without a `members` array has none. An account the server
  names again after its removal counts again (N94). The count is worked out
  when the listing's answer is read, so an account removed later stays in it
  until the next answer.
- Tests: `TestN35_MemberCount`, `TestN35_NotJoinedCount`,
  `TestN35_NotJoinedCountsUsers`, `TestN35_NotJoinedThreadCountsUsers`,
  `TestN35_TotalAnyOrder`, `TestN35_PeopleRoomMoreFollows`,
  `TestN35_TotalFollowsMemberships`, `TestN35_BadMemberCount`,
  `TestN35_PeopleRoomMoreYourNewID`, `TestN35_PeopleRoomMorePastOldIDs`.

### N36. Where a message sits in a room's pane (§2.2, §3.5.3, §4.4)

The spec defines a message's identity (`message_id` is the `log_id` of its
creation) and the replay rule, but not where a client shows it. §4.4 says
"Clients move the message" without saying whether a moved message appears
at its creation time or at the move. An old message that comes back by a
late edit (`history.json` `floor-advances-with-old-message-id-retained`)
raises the same question.

- Question: is display order the creation time (`message_id`), the time of
  the winning snapshot (`log_id`), or the client's choice?
- Interim: order by numeric `message_id`. A message shown only because its
  winning `log_id` lies in a segment is marked "↑ earlier message"; in
  direct mode it is shown unmarked at its `message_id`. Local rows sit at
  their `log_id` on the same clock (§2.1). Design §4.4.
- Test: `TestN36_MovedMessageSortsByMessageID`.

### N37. Memory caps that drop records inside a segment (§4.2.1, §4.2.2, §4.7)

The spec sets no client limits (§5.6 covers frames and `ext`). The design
bounds memory (docs/DESIGN.md §4.6) mostly with `Trim`, which keeps I1. The
count caps below cannot: they drop records whose `log_id` lies inside a
segment, so for those records the client does not hold "every record" of the
segment.

- Reaction sets past 1 000 on one message: further users' sets are not kept,
  only counted (`ReactionsNotKept`, distinct users with a non-empty set, up
  to 9 000; a user kept later is no longer counted). Which users are kept
  depends on arrival order; a kept user's set still updates. The count is an
  upper bound: a counted user may since have removed their reaction.
- Members past 10 000 in one room: a `members` list keeps its first 10 000;
  without `member_count` the count becomes the number of distinct valid users
  sent (N35 otherwise clears it). Memberships of further users are not kept,
  so a leave of a user in the cut list is lost and they show as a member
  until the next `members` list. Memberships at or below a list's position
  are dropped (the list holds them), so they do not fill the cap. A
  membership dropped past the cap moves neither the held count nor the total
  (N35, slice M4.4a1). Should a later list come with a lower position or
  none, those memberships are not restored; frames are ordered and
  `latest_log_id` does not decrease, so this is not expected.
- Moved messages remembered by `Trim` past 10 000: the oldest are forgotten.
  A stale page of the room a forgotten message left can then install it there
  in its old state (also when it was later deleted), with no row to warn,
  until the newer record is loaded again or the room is reset.
- A room evicted past the room limit (not joined, not tracked, not in view)
  goes with its floor and record `log_id`. A later frame with a bound raises
  the floor again and reports it (`FloorsRaised`); the session trims every
  room it reports, tracked or not (N5).
- Emojis past 256 in one user's set: the set keeps its first 256 distinct
  emojis in the order given (duplicates and U+FE0F variants collapse first,
  and a duplicate of a kept emoji is no cut); the rest are dropped with one
  `store: record dropped` log line per set cut, and the UI shows nothing.
  Bounds the dedupe's work and the view build's work over one set; one
  message can still hold 1 000 sets of 256 (a known gap, DESIGN §9.10).
  For M3, which sends reactions: a `reactions` request carries my complete
  set (§4.7), so one built from my own set cut at the cap removes the rest
  on the server, and a "remove" of an emoji past the cap looks done.
  Decided 2026-12-16: such an intent, add or remove, fails and is not sent
  (docs/DESIGN.md §5.4: a cut set never counts as "already holds" in step 1,
  so both reach the failure in step 3). M3.6a1 (B4) built it: the store
  marks a cut set (`UserSet`, not `Complete`), and a reaction on it fails
  `SetCut`.
- Reaction sets dropped later, by `Trim`, `Evict`, a trim of the middle,
  `ResetRoom` or `ForgetUser` (M3.6a1): the store does not mark them
  (the user, 2026-12-21). It marks only what it cuts as it applies a
  record: a set cut at the emoji cap, a user counted past the set limit
  (with the `log_id` counted: an older record, which backward paging
  brings after newer ones, is ignored and does not clear the count), and,
  past the count's cap, every user with no kept set on the message. A set
  dropped later reads as held: with no set kept, my set is empty, as for
  a message not held (M3.6a1, B6). A set cut or counted fails a reaction
  `SetCut` (found by the M3.6a1 code reviews, 2026-12-21).
  Cost: a reaction on a message whose set of mine was dropped later is
  built from my set as held and can remove emojis of mine dropped from
  memory. Where history can be loaded, N179 refuses it while the set may
  be behind, as after a trim. What is left: a server without `history`, a
  room not tracked or with no segment (`ResetRoom`), and a set dropped with
  its range still loaded (`ForgetUser`). Accepted as a known gap (the user,
  2026-12-25): it is rare, and not seen in use.
- Interim: accept all six. The UI marks the reaction totals past the set
  cap and the member list as incomplete; a set cut at the emoji cap is not
  marked (decided 2026-12-16). The rest of I1 (messages, coverage) is
  unaffected; the limits are `store.Limits` fields, set in code.
- Tests: `TestN37_ReactionSetsPastLimitCountedNotKept`,
  `TestN37_ReactionCountedThenKept`, `TestN37_MemberListCut`,
  `TestN37_ForgottenMoveCanGhost`, `TestN37_ViewCountsNotKept`,
  `TestN37_ReactionEmojisPastLimitDropped`,
  `TestN37_ReactionEmojisCutOnlyPastCap`, `TestN37_ReactionEmojiDedupeLinear`,
  `TestN37_ReactionEmojiKeySetLookupOneStep`,
  `TestN37_ReactionEmojisCutSetReplaces`, `TestN37_UserSet`,
  `TestN37_UserSetForgotten`, `TestN37_OlderRecordAfterNewer`,
  `TestN37_ReactionCutSetFails`,
  `TestN37_DroppedMembershipMovesNoCount`,
  `TestN37_CutListMoreInRoomName`.

### N38. The byte budget is not a hard bound (docs/DESIGN.md §4.6, S-M9, V-S-6)

`Evict` can only drop what I1 lets go. Some records can never go: records of
joined rooms (their number is the server's); records above `C` while the
room's recovery runs (`SetRecovering`: its pages are covered only when it
completes); reaction sets above `C` of a failed room (only its messages
above `C` are dropped); and messages above `C` of a room that is no longer
tracked but keeps its segments (`history` went away, docs/DESIGN.md §5.6),
where no failure row would mark a hole. A hostile server can also spread
records so that the steps reach little of them (for example, reaction sets
of messages that are not loaded inside segments).

- Interim: `Evict` reports `Over` when the store is still past the budget
  after every step, and then skips the budget until it grew by a further
  1/64, so a stuck store does not repeat the work on every frame. The session
  decides what to do (M2.1): show a notice, stop tracking rooms not in view
  (their segments can then go), or reconnect.
- M2.1d2: the session calls `Evict` after each frame and reply, once its
  records are applied and covered. Until the UI has a view (M2.2), it only
  writes `Over` to the log when it changes; the notice and the choices
  above come with the UI.
- Tests: `TestN38_OverBudgetReported`; `TestEvictKeepsForwardFillOfRetry`
  (nothing above `C` goes while a recovery runs); `TestEvictAfterFrames`.

### N39. A room in both `joined` and `left` of one result (§4.2.1, §4.2.3)

A `room_list` with `latest_log_id` lists the rooms the user left since that
position in `left`, and the joined rooms that changed in `joined`. A leave
and a rejoin since the position could put one room in both. The spec does
not say whether that can happen, nor which wins. The same question holds for
`room_update`.

- Interim: in `room_list`, `joined` wins (it is the current state). In
  `room_update`, `left` wins (a frame reports one change, and the leave is
  the later one when both are present).
- Tests: `TestN39_JoinedWinsOverLeftInRoomList`,
  `TestN39_LeftWinsInRoomUpdate` (M2.2c: the room is not reported joined,
  and the session does not track it; it used to start a recovery for a
  room nobody shows), `TestN39_LeftWinsInRoomUpdateRoomList` (the
  RoomList the session sends leaves it out).

### N40. What "compared after normalization" covers (§1)

§1 says clients identify a server by its address "compared after
normalization" (RFC 3986 §6.2.2 and §6.2.3). Those sections leave open
points that decide whether one server gets one key: an international host
name (U-label or A-label), leading zeros in a port (`:0443`), an empty query
(`?`), a trailing dot in the host (`chat.example.`), non-ASCII bytes in the
query, and names that a resolver may read as IP addresses (`127.1`,
`0x7f.0.0.1`). The same comparison governs `server=` in an email link
(§4.11.2) and an Apron link (A.4).

- Question: which normal form do clients compare, beyond §6.2.2 and §6.2.3?
- Interim: the A-label (punycode), and only a host whose A-label maps to
  itself; port leading zeros folded, then the default port removed (N8);
  an empty query kept as `?`; non-ASCII, space, and control bytes in the
  query percent-encoded; a trailing dot, an underscore, and a host whose
  last label is a number or `0x…` refused. Design §7.6.
- Code: `internal/addr/addr.go` (`Normalize`). Tests:
  `TestN40_OneKeyPerServer`, `TestNormalize`, `TestNormalizeRejects`,
  `FuzzNormalize` (a key normalizes to itself).

### N41. `server.ping` of 0 or less (§1, §3.1)

§3.1 types `ping` as "seconds between client pings" and §1 says clients
send pings "at that interval". It does not say what `0`, a negative number,
or a fraction too small to honor means. Design §9.8 clamps the interval to
5 s – 10 min, which would turn `0` into a ping every 5 s.

- Question: is `ping: 0` the same as no `ping`?
- Interim: a value of 0 or less (or `null`) is no `ping`: the client
  sends no `ping` frames and uses WebSocket-level pings every 30 s instead
  (Design §5.2 step 3). A positive value is clamped to 5 s – 10 min, so
  `0.01` pings every 5 s. A `ping` that is not a number (`"30"`) makes the
  first `server` frame invalid, like any other mistyped field.
- Code: `internal/client/wire.go` (`setPing`), for `Session` and `Bare`.
  Test: `TestN41_PingZeroIsNoPing`; the clamp: `TestPingClamped`.
  A later frame that restarts the pings stops the WebSocket pinger
  between pings only, never mid-write (the library closes the connection
  then): `TestN41_StoppedPingerKeepsWriteInProgress`; a stopped pinger
  sends no more pings: `TestN41_StoppedPingerSendsNoMore`.

### N42. `auth` result without `you` and without an error (§3.2, §3.2.2)

§3.2.2 says a result without `you` means "nothing was authenticated", which
fits a step of a multi-step scheme. For a one-step scheme (`guest`, `token`)
it does not say what the client does next: no `denied`, no `retry_after`.

- Question: what does a client do with such a result for a one-step scheme?
- Interim: `SignedOut` with the reason "the server's sign-in result has no
  identity"; no automatic retry, since the same request would give the
  same result.
- Code: `internal/client/signin.go` (`authResult`); for a page sign-in,
  `internal/signin/signin.go` (`run`) ends `login` with the same reason and
  stores nothing. Tests: `TestN42_AuthResultWithoutIdentitySignsOut`,
  `TestN42_LoginResultWithoutIdentity`.

### N43. An id-less error before the `server` frame (§1.1, §3.1)

§3.1 says the server MUST send a `server` frame "immediately", and §1.1's
example is a "Server at capacity" `retry_after` error with no `id`, sent
before closing. A server at capacity may send that error first, before any
`server` frame.

- Question: is an id-less error allowed as the first frame?
- Interim: yes. It is handled as at any other time (a notice; `denied`
  signs out), not as "not an Apron server". Its `retry_after`, clamped,
  reaches the caller when the connection then ends.
- Code: `internal/client/loop.go` (`connError`, `handle`), and the bare
  connection of a page sign-in, `internal/client/bare.go` (`ConnError`,
  `ended`): there the notice and the clamped `retry_after` are the error of
  a dial or an auth whose connection ended; `login` prints both
  (`internal/signin/signin.go`, `dial`). Tests:
  `TestN43_CapacityErrorThenClose`, `TestN43_BareCapacityErrorThenClose`,
  `TestN43_BareNoticeThenServer`, `TestN43_LoginServerAtCapacity` (`login`
  shows the message and the wait).

### N44. What `#name` names when titles collide (§3.4, §4.2.4)

A room has a `room_id` and a `title`. Users name rooms by title, but nothing
makes titles unique, and a title may equal another room's `room_id`. So
`tail '#general'` (and later `/join #general`, mentions of rooms) could mean
several rooms, and someone who can create a room titled `general` could get
into its output under the same label.

- Not a spec question: the spec need not make titles unique. The question
  is ours: what the client does with a name.
- Interim: an exact `room_id` wins. Otherwise a title counts only when exactly
  one joined room has it; when several do, `tail` exits 2 and lists their ids.
  The match is made at each room listing and join until it resolves (a title no
  joined room has prints once you join it; two rooms with it in one later
  listing or join end `tail` too, and once one room matches, a second joined
  later changes nothing), and output is filtered by id from then on. A room
  matched by its title that a later full room list (a full listing, or a join or
  leave) no longer has (a new identity, a leave) is forgotten, and the title
  matched again in that list by the same rules; with no match `tail` says
  `#<name> is not among your joined rooms now; printing it once you join it`,
  once (the user's decision, 2026-12-19). A partial listing never forgets a
  match; a name matched as a `room_id` stays pinned, as before. A join is
  matched only on a connection with a full room list: where `room_list` was
  refused (N62) or the server has no `rooms`, only a listing can resolve the
  name. The no-match line waits for a full listing (a partial one, N6, may leave
  a joined room out), except on a server with no `rooms`, whose partial listings
  are the only ones: the first says `no room is #<name> yet; this server has no
  room list, so name the room by its id` (messages there carry the room's id,
  not its title; the user's decision, 2026-12-19). On a server with `rooms`
  where `room_list` was refused (N62) the same silence would hide the
  filter, so a `Live` with no full listing on the connection, while the name is
  unresolved, says `this server refused the room list, so #<name> prints only
  if it is a room id, not a title` (a room id, which prints there, gets it
  too: nothing tells the two apart at the `Live`; the user's decision,
  2026-12-20); a later full listing still resolves the name. Each listing
  starts with no full listing, so a refused one after a full listing on the
  same connection (a re-listing at a change of identity, N84) says it too.
  The line is said once per run, and once more after each line that promises
  `printing it once you join it` (the user's decision, 2026-12-23).
- Code: `cmd/apron-tui/tail.go` (`tailer.rooms`, `tailer.resolve`,
  `tailer.roomList`, `tailer.lose`). Tests:
  `TestN44_RoomFilterAmbiguousTitle`, `TestN44_TitleJoinedLaterPrints`,
  `TestN44_TitleNoMatchSaidOnce`, `TestN44_TitleJoinedTwiceLaterExits`,
  `TestN44_RoomListResolution`, `TestN44_LaterListings`,
  `TestN44_RoomListHostile`, `TestN44_AmbiguousTitleSaidOnce`,
  `TestN44_AmbiguousTitleOnceOverServer`,
  `TestN44_RoomListChurnKeepsNoTitles`,
  `TestN44_ResolvedByTitleStatusLinesFollowFilter`,
  `TestN44_PartialListingNoMatchSilent`,
  `TestN44_RoomlessPartialListingSaysNoMatchOnce`,
  `TestN44_ResolvedByTitleResumeSavesOnlyTailed`,
  `TestN44_TitleRematchedAfterLoss`, `TestN44_TitleLostSaysJoinHintOnce`,
  `TestN44_TitleLostTwoRoomsExits`, `TestN44_LossKeepsIDMatchAndPartial`,
  `TestN44_TitleLostAtRoomListOrder`, `TestN44_ListingRefusedSaysNameByID`,
  `TestN44_ListingRefusedLineCases`,
  `TestN44_ListingRefusedThenListedResolves`,
  `TestN44_ListingRefusedLineSanitizesName`,
  `TestN44_RoomlessThenRefusedSaysBothLines`,
  `TestN44_RefusedAfterJoinPromise`,
  `TestN44_RelistRefusedCorrectsPromise`.
- `/join #general` (M3.1d3, 2026-12-18; the user's decision, the slice's B4)
  looks in order: the joined rooms and threads, by `room_id` then by the name
  the sidebar shows; then the known rooms and threads not joined (N197), by
  exact `room_id` only (M3.10d, B15; the user's decision, 2026-12-23); then the
  last listing of the rooms not joined, by `room_id` then by title. So a joined
  room's name comes before the `room_id` of a room not joined: with a joined
  room named `general` and a room not joined whose ID is `general`, `/join
  general` says `already in #general`, and the other room can't be joined by
  that name. Two matches at one step say `#general matches 2 rooms: use the
  room_id` and send nothing. A known room's `room_id` comes before any title of
  a room not joined, so another room titled as that ID is not joined in its
  place, and no listing is asked for that could bring one. The `o` view names
  no `/join <room_id>` any more: it opens a known room to read, by its ID,
  also beside a joined room of that name (M3.10j1, B1, B2), and asks the
  server about one not known, then opens it to read (M3.10j2, B2). While the
  connection is up but not live only the joined rooms are looked in: the known
  rooms and the listing wait for the room list, which may bring a joined room
  of the name (fix-join-before-live-listing). Three cases join without that
  room list: a connection that ends while the line waits looks the name up in
  this order in what is kept, as `/join` typed offline does; a line whose ask
  was made at Live keeps that wait when a relist takes the connection back to
  `Listing`, and the ask's answer settles it there; and the name or ID of the
  room open to read joins that room at once (M3.10i, B18), when no joined room
  known by then has the name. Code: `internal/ui/join.go` (`joinLookup`,
  `joinFind`, `joinLine`, `loseForLive` and `namesOpenRoom`). Tests:
  `TestN44_JoinJoinedNameBeforeListedID`,
  `TestN44_JoinBeforeLiveWaitsForTheRoomList`,
  `TestJoinBeforeLiveDropUsesTheListing`, `TestJoinBeforeLiveDropLooksUp`,
  `TestKnownRoomJoinAgainWhileItsAskOutlivesLive`,
  `TestKnownRoomJoinText`, `TestKnownRoomJoinTextReachesTheRoom`,
  `TestKnownRoomJoinAfterAWait`, `TestKnownRoomJoinByTitle`.

### N45. Does a server deny a token on a connection without `Origin`? (§3.2.1, §4.10, §4.12.4)

An app sends no `Origin` (§4.12.4). §4.10 lets a server accept a token from
a passkey finish with `credential` only on a connection whose `Origin` is the
ceremony's origin. §4.12.4 says servers MUST NOT refuse a token from a code
sign-in because of `Origin`. Other tokens, such as one from the demo's
`/invite-device` command or an invite (B.3), are covered by neither rule.

- §4.10.1 has the same rule for the token of a passkey finish with `code`,
  which is how this client signs in with a passkey (M1.3).
- §3.2 ("which credentials an offered scheme accepts is server policy")
  makes a refusal of other tokens conformant: this entry is *observe*, not
  a spec question.
- Observed on the demo (`apron-cloudflare-demo/11`), 2026-12-01: an
  unknown token gets `denied` with the message "This connection sends no
  Origin; passkeys need a configured origin". That may be the message for
  any bad token on such a connection, or a refusal of every token there.
- Observed on the demo, 2026-12-01: a valid `/invite-device` token signs in
  without `Origin` (`apron-tui tail --token-stdin --save`), so the message
  above is the demo's answer to an unknown token, not a refusal of tokens
  from apps.
- Observed on apron-go/10, 2026-12-01: a token from `/invite-device <name>`
  signs in without `Origin` too.
- Observed on both, 2026-12-01 (M1.3b, `login --debug` with stdin closed):
  a webauthn `login` begin on a connection without `Origin` gets `external`
  alone, without `challenge_id` and `public_key`, as §4.10.1 allows "for a
  connection whose origin the server does not allow". Its `url` is the
  server's `/passkey` page.
- To observe (M1.3b hand check): a token from a passkey finish with `code`
  must work without `Origin` (§4.10.1); if it does not, that is a server bug.
  Observed on a local apron-go/10 (aprond at its last v10 commit),
  2026-12-02: it works; the demo is not observed yet.
- Observed on a local apron-go/11 (apron-server-go `3b08304`), 2026-12-02
  (M2.1d2 hand check): a token from an email sign-in (§4.11.3) works only on
  connections with the `Origin` of the connection that signed in. Made on
  a connection with `Origin`, it is refused without one ("Session expired;
  sign in again"), and the other way round. §4.12.4's rule covers tokens
  from a code sign-in only, so this is server policy. A token for `tail`
  comes from a sign-in without `Origin`.
- Interim: send no `Origin`, for every scheme. A `denied` is shown with the
  server's message, and the session is signed out.
- Code: `internal/client/ws.go` (`dial`), used by the bare connection of
  `login` too. Tests: `TestN45_TokenSignInSendsNoOrigin`,
  `TestN45_PasskeyFinishSendsNoOrigin`.

### N46. A stored token when `token` is only in `server.signup` (§3.2, B.3)

With `signup`, `auth` lists the schemes that sign in and `signup` the
schemes that create an account. A server that lists `token` only in
`signup` may accept invites (B.3) and nothing else.

- Question: should a client send a stored session token to such a server?
- Interim: yes. `Auth.scheme` is "one of server.auth or server.signup", and
  a `denied` signs out with the server's message.
- Code: `internal/client/signin.go` (`offers`, `granted`). Test:
  `TestN46_TokenInSignupOnlyIsSent`.

### N47. A result's `token` when the server offers no `token` scheme (§3.2.1, §4.10)

§4.10 says a passkey finish MAY return a token "if the server also lists
`token`". §3.2.1 has no such condition for other schemes: a guest result
may carry a token on a server whose `auth` and `signup` lack `token`. Using
it would send `scheme: "token"`, which that server calls `unsupported`
(§3.2).

- Question: does a token in a result imply that `token` sign-in works,
  whatever the `server` frame lists?
- Interim: a token is kept only when the server offers `token`. Otherwise
  the account keeps its scheme, so a guest (decision D1) signs in again as a
  guest instead of being stranded.
- Code: `internal/auth/store.go` (`Grant.Signed`), and
  `internal/signin/finish.go` (`finishLogin`), where such a token is not
  stored at all (N53). Tests: `TestN47_TokenFromServerWithoutTokenScheme`,
  `TestN47_TokenNotOfferedNotKept`, `TestN53_TokenNotOfferedStoresNothing`.


### N48. `name` on a sign-in to an existing identity (§3.2, §3.3.2, B.3)

§3.2 says `name` and `user_id` "are optional requests, and work with any
scheme", and its example sends `name` with `scheme: "token"`; B.3 sends one
with an invite. §3.3.2 makes `me` the way to rename.

- Question: does `auth.name` rename an existing account, or matter only for
  an identity that the sign-in creates? Should a client send it again on
  every reconnect?
- Interim: `--name` is sent with every scheme, on each sign-in; `you` in the
  result is what counts. `login` sends it on a register begin and on every
  finish, since an account can be made when the code is redeemed (§4.10.1,
  §4.12.4). It is not sent when `login --register` adds a passkey to the
  stored account (neither on its token sign-in nor on the begin or finish):
  there it could only rename an account the user did not mean to change.
- Observed: the demo ignored `name` for a new guest (2026-12-01). A local
  apron-go/10 (aprond at its last v10 commit) ignores `name` on a token
  sign-in to an existing account and uses it for the account a passkey
  registration makes (2026-12-02). It is also the passkey's WebAuthn
  user name, which a password manager shows: without `name`, a new
  account's first passkey is named "Apron" (1Password showed the host),
  and a passkey added later carries the account's name or user id
  (apron-go's `passkey.go`, 2026-12-02).
- Code: `internal/client/signin.go` (`granted`), `internal/signin/signin.go`
  (`page.finish`, `name`), `internal/signin/schemes.go` (`direct`). Tests:
  `TestN48_TokenSignInSendsName`, `TestN48_PageFinishSendsName`,
  `TestN48_LoginTokenSendsName`, `TestN48_AddPasskeySendsNoName`.

### N49. A session that does not save a returned token (§3.2.1, §5.2, B.3)

"Clients save the latest `token`" (§3.2.1). A run with `--token`,
`--token-stdin`, or `$APRON_TOKEN` writes nothing (decision 5, Design §7.6).
When its result carries a token, the token it was given may now be replaced
(and rejected later, §3.2.1), and an invite's new identity (B.3) is lost at
exit.

- Not a spec question: decision 5 is ours.
- Interim: keep the new token in memory for the run, and say so: `tail`
  prints `the server issued a new token; it is kept for this run only` and
  `--save stores it for later runs`. The token itself is never printed.
  The `--save` line prints only in a run whose account was given for that
  run alone, without `--save`: a session is also ephemeral after any
  refused or failed save (a newer account file, Design §7.7; another user's
  account; a lock lost to a logout), where `--save` is no way out.
- Code: `internal/client/signin.go` (`authResult`), `cmd/apron-tui/tail.go`.
  Tests: `TestN49_EphemeralNewTokenWarns`,
  `TestN49_RefusedSaveNoSaveHint`.

### N50. How `iss` is compared, and a redirect without `iss` (§4.12.1, §4.12.3, §4.12.4)

Two questions that N16 did not settle.

- **The form of `external.issuer`.** §4.12.1 calls it "the authorization
  server of `url`" and does not say whether it is an origin or an RFC 9207
  issuer identifier, which may have a path. RFC 9207 §2.4 compares `iss`
  with the issuer identifier as a simple string, so two issuers on one host
  differ by path.
- **A redirect without `iss`.** §4.12.3 says the page redirects "with
  `code`, `state`, and `iss`". RFC 9207 has a client reject a redirect
  without `iss` when the authorization server is known to send it.
- Interim:
  - An `issuer` without a path (or with only `/`) is an origin, and `iss`
    is compared by origin, so `https://chat.example/` and
    `https://chat.example:443` match. An `issuer` with a path is compared as
    a string, apart from a trailing `/`. The server's origin, when `issuer`
    is absent, is compared by origin.
  - A redirect without `iss` is taken: `resource` binds the code to this
    server (§4.12.2, §4.12.4), and a pasted address may lose its last
    parameter.
- Code: `internal/auth/oauth.go` (`Attempt.Check`). Tests:
  `TestN50_IssuerComparison`, `TestN50_MissingIssAccepted`.

### N51. An unescaped URL in the redirect's query (§4.10.1, §4.12)

The spec's examples put `iss` in the redirect unescaped
(`…&iss=https://chat.example`), which is legal in a query. A browser may
also show the query decoded.

- Not a spec question: the paste parser takes a scheme only at the start of
  the paste, never from `://` in the query.
- Code: `auth.ParseRedirect`. Test: `TestN51_UnescapedIssInPaste`.

### N52. Lifetime and reuse of `external.url` (§4.10, §4.10.1, §4.12.1)

The begin result's `external.url` is the page that the user opens. The spec
does not say whether that `url` may be used for more than one authorization
request, how long it stays valid, or whether it outlives the begin's
connection; §4.10 says "a disconnect cancels" the ceremony, and a server may
put a one-time value in the query of `url`.

- Question: may a client build a second authorization request (new `state`,
  new verifier) from the same `url`, also after the begin's connection
  dropped?
- Interim: yes. After a time-out or a stale paste, Enter builds a new
  attempt from the same `url`: the code is bound to `client_id`,
  `redirect_uri`, the challenge, and `resource` (§4.12.3), and finishes "on
  any connection" (§4.10.1), not to the begin. A server that refuses it
  shows its own error on the page, and the user can cancel and run `login`
  again.
- Possible refinement: begin again when the bare connection is still alive.
- Code: `internal/signin/signin.go` (`attempt`). Test:
  `TestN52_NewAttemptReusesPageURL`.

### N53. A passkey sign-in on a server that does not list `token` (§3.2.1, §4.10)

A passkey finish may return a token only "if the server also lists `token`"
(§4.10). A server with `auth: ["webauthn"]` alone is valid; on it, a client
that cannot keep the finish connection open has nothing to store, and
`login` can never leave the user signed in for later runs.

- Question: is such a server meant to be usable by clients that sign in
  through the page, and how (keep the finish connection)?
- Interim: `login` says who signed in, then that the server gave no token
  to sign back in with; it stores nothing, does not add the server, and
  exits 1. Whether `token` is offered is read from the server frame that
  held when the finish was sent (N47).
- The UI (M2.3d2) does not adopt the finish connection: its sign-in is
  `login`'s, on a `Bare` connection that closes when the sign-in ends
  (S-L3), and a server that signed in connects through a new `Session`
  from the stored account. On such a server the UI shows the same
  failure as `login`, under the welcome screen's field or in the status
  bar. (Settled for M2.3 in docs/PLAN.md row M2.3d; the question to the
  spec stays.)
- Code: `internal/signin/finish.go` (`finishLogin`),
  `cmd/apron-tui/signin_ui.go`. Tests:
  `TestN53_NoTokenStoresNothing` (a result without `token`),
  `TestN53_TokenNotOfferedStoresNothing` (a token from a server that does
  not offer `token`), `TestN53_UISignInNeverAdopts` (the UI's sign-in
  closes its connection; the server connects through a new session).

### N54. A finish whose reply was lost (§1.2, §4.12.3, §4.12.4)

A code is single use (§4.12.3), and "a failed redemption MAY use up the
code" (§4.12.4). When the connection ends after the client sent the finish
and before the reply came, the client cannot tell whether the server
redeemed the code. §4.10.1 says a code finishes on any connection, but not
whether sending the same code and verifier again gives the same result.

- Question: is a redemption idempotent for the same `code` and
  `code_verifier`, at least for a short time, so that a client whose reply
  was lost can get the result again?
- Interim: the finish is sent once more, on a new bare connection (S-L3).
  When the server refuses it, `login` shows the server's message and says
  that the connection was lost after the code was sent and that the server
  may have used the code; run `login` again. A code that already went out
  on a new connection (after a silent one, docs/DESIGN.md §7.3 step 9) is
  not sent a third time. Every other error after the code went out whose
  outcome is unknown (the redial fails, no reply within 30 s) also says to
  run `login` again. A cancel (`Ctrl+C`, `Ctrl+D`, `Esc`) after the code
  went out is reported as `sign-in cancelled`: the user chose to stop, the
  token, if the server issued one, is not stored, and a new sign-in gets a
  new one (M2.3d1's review). A cancel key read only after the finish's
  reply came is no such cancel: the sign-in happened, so it is kept,
  with the line `The server had already signed in when the key was
  pressed: the sign-in is kept.` (as a direct sign-in already did), and
  when adding a passkey the run goes on to the new passkey's link (the
  user, 2026-12-20). A `SIGINT` is the same press there (2026-12-25).
  Presses are counted: the kept line uses up one, the first one after it
  is that press repeated and is dropped (not in an addition), and the
  rest act on the next step. The end of the context (`SIGTERM`, or the UI
  closing) prints no kept line and cancels, except where a save is still
  finished first: an only copy's (N55), and an addition's (N59;
  docs/DESIGN.md §7.1, steps 4a and 8).
- Code: `internal/signin/signin.go` (`run`, `round`, `finishError`),
  `internal/signin/input.go` (`leave`). Tests:
  `TestN54_FinishRetriedAfterLostReply`, `TestN54_RedialFailsAfterLostReply`,
  `TestFinishError`; `TestLoginSilentRedialSendsOnce` for the limit;
  `TestN54_PageFinishKeptAfterCancelKey`,
  `TestLoginRegisterFinishKeptAfterCancelKey`,
  `TestN54_SignInKeptAfterSIGINT`, `TestN54_TwoPressesInOneReadAsSignedIn`,
  `TestN54_PressesAsSignedInElsewhere` for the kept finish.


### N55. When a token is "the only way back" (§3.2.1, §3.2, B.3)

§3.2.1 says a client SHOULD tell the user when a returned token is the only
way back into the account and the server offers another scheme. A guest's
token is. A token in the result of `scheme: "token"` may be an invite's new
account (B.3), or a rotation of a device token on an account that already has
a passkey (§3.2.1, §5.2): the wire does not tell them apart, and nothing lists
an account's credentials.

- Question: how does a client know that a token is the only way back? Could
  the result say so, or say that the token was rotated?
- Interim: after a guest sign-in whose result has a token, on a server that
  offers `token` and `webauthn`, `login` says the token is the only way back
  and how to add a passkey. After a token sign-in whose result has a token, it
  says so conditionally ("If this token is the only way back…"), and not at
  all when the stored account is the same user (a rotation). A server that
  offers only `external` gets no hint, since no passkey can be added there.
  The UI (M2.3d2) shows the same notice once it resumes: the status bar's
  `signed in` notice counts it, and it stays in the pane as an
  `apron-tui` notice. Since such a token may be the only way back, a
  Ctrl+C or `SIGINT` while it is stored does not drop it: a guest's token
  and a new token a token sign-in's result carries (an invite redeemed)
  are kept, with a line saying it is being saved, in `login` and in the
  UI's sign-in (the user, 2026-12-09). The same holds for `Ctrl+C`,
  `Ctrl+D` or `Esc` read while the store waits for the token lock: the
  line is said and the wait goes on, and a question before replacing
  another user's account that follows the wait is still asked (the
  user, 2026-12-20). Any press before that question (a key or a
  `SIGINT`) does the same, whether the lock was free or not: the line is
  said, once for each save, and the question is asked and waits
  (2026-12-25). The end of the context says the line too and the store
  finishes, but no question is opened: where one is needed the sign-in is
  cancelled, with the lost note. A rotated stored token is saved under
  the auth's own lock and not a second time, so it never waits, if the
  store still held that account when the lock was taken and the server
  still offers token sign-in at the reply (`directAuth`); else it is
  saved as any new token is. When the store still fails, or the question
  before replacing another user's account is answered no or cancelled
  (by a key or a signal), login says
  the token was not stored. A page sign-in (passkey, external) whose
  result carries a token still cancels on Ctrl+C during the store, until
  the store has the token lock: the passkey stays a way back, but if
  that token replaced an earlier one, the server may reject the old one
  (§3.2.1), so the next start may show `signed out` until a new sign-in.
- Code: `internal/signin/schemes.go` (`onlyWayBack`),
  `internal/signin/run.go` (`note`), `internal/signin/finish.go`
  (`finishLogin`), `internal/ui/signin.go`. Tests:
  `TestN55_RotationNoHint`, `TestLoginTokenInvite`,
  `TestLoginGuestWithTokenOnlyWayBack`, `TestSignInOutcomeNotes`,
  `TestSignInFromWelcome`, `TestLoginInterruptKeepsNewToken`,
  `TestLoginSecondSIGINTKeepsGuestToken`, `TestN55_StoreFailureWarnsLost`,
  `TestN55_CancelAtReplaceQuestionWarnsLost`,
  `TestN55_CancelKeyDuringLockWaitKeepsNewToken`,
  `TestLoginReplaceCancelKeyDuringLockWait`,
  `TestLoginReplaceQuestionCancelKeys`,
  `TestLoginSignalAfterYesWithSecondQuestionCancels`,
  `TestLoginSignalAfterYesWithUnreadableFileCancels`,
  `TestN55_CancelKeyBeforeQuestionKeepsNewToken`,
  `TestN55_PressBeforeQuestionSaysSavingAndAsks`,
  `TestN55_SIGTERMOpensNoQuestion`, `TestN55_GuestSavingLineOnce`,
  `TestN55_SaveFailsAfterPress`, `TestN55_NoTerminalAfterPressAndEnd`,
  `TestStoredSignInIsSavedOnce`.

### N56. `action: "register"` and `server.signup` (§3.2, §4.10)

§3.2 says `server.signup` lists the schemes that create an account; §4.10 says
that server policy decides who may register, and that a registration on a
signed-in connection adds the passkey to that account.

- Question: is a new-account register allowed when `webauthn` is only in
  `server.auth`? Is an addition allowed when it is only in `server.signup`?
- Interim: `login --register` sends `action: "register"` whenever `webauthn`
  is in either list, and shows the server's refusal as it is. Without
  `--register`, a register begins only when `webauthn` is in `server.signup`
  alone (docs/DESIGN.md §7.2 row 4; P-m6).
- To observe on apron-go/11 and the demo: `login --register` with and without
  a stored account.
- Observed on a local apron-go/10 (aprond at its last v10 commit),
  2026-12-02: with `webauthn` in `signup`, a registration without an
  account makes one. With `signup` empty, the begin is refused: "Sign in as
  a guest, or present an invitation, before adding a passkey". With a
  stored account, the addition needs a passkey sign-in first (N59).
- Code: `internal/signin/schemes.go` (`pagesFor`, `choose`). Test:
  `TestN56_RegisterWithWebauthnInAuth`.

### N57. The finish result of a passkey addition (§4.10.1, §4.12.4, §3.2.1)

A passkey added on a connection signed in to an account (§4.10, §4.10.1)
returns a sign-in result like any finish.

- Question: may its `you` differ from the account the connection was signed in
  to? Does a `token` in it replace the stored one, or is it a second session?
  After a lost reply (N54), was the passkey added?
- Interim: a `you` that differs changes nothing, and `login` says that a
  passkey may have been made for that user and exits 1. A `token` replaces the
  stored one when the server offers `token`. After a lost reply the finish is
  sent once more (N54) on a connection that signs in with the stored token
  first, and an error says to check the server's passkey list before running
  `login --register` again.
- Code: `internal/signin/finish.go` (`finishAdd`), `internal/signin/signin.go`
  (`redial`, `run`). Tests: `TestN57_AddFinishOtherUserChangesNothing`,
  `TestN57_AddRedialSignsInFirst`.
- Observed on a local apron-go/10 (aprond at its last v10 commit),
  2026-12-02: `login --register` on an account noted `passkey` ran the
  passkey sign-in, then the registration; the finish returned `you` as the
  same user and a token, the account then had two passkeys, and the stored
  token was the account's only live session.

### N58. The conformance driver's adapter contract (`tests/conformance/conform_client.py`)

Not PROTOCOL.md: the docstring of the spec's sign-in conformance driver,
which `cmd/apron-conform-adapter` implements.

- Question 1: the docstring says that `done` for `redirect` means "the
  client has been handed the URL". The driver logs `delivered` only after
  it reads `done`, and looks for the redemption only after `delivered`. An
  adapter that sends `done` once the client has the URL can lose a fast
  redemption: a false FAIL on a good flow, and a false PASS on
  `wrong_state` and `decline`. Should `done` go out before the handover?
- Question 2: `ready`'s `rp_id` is "an RP ID that the client's platform
  accepts … and for which the platform holds a discoverable passkey". A
  terminal client has neither: it always uses the passkey page (§4.10.1).
  Without `rp_id`, `webauthn.A1.rp-id` skips, and the passkey page gets no
  check for the clients it was written for. May such a client declare any
  RP ID?
- Interim: `done` goes out before the handover (the conservative reading:
  a refusal's wait starts a moment early). The adapter declares `rp_id`
  `localhost` (`--rp-id`); the check then shows the begin, the `/passkey`
  page, and a finish with `code` and no `credential`. Both are disclosed
  in docs/DESIGN.md §11.
- Code: `cmd/apron-conform-adapter/adapter.go` (`handle`, `redirect`,
  `serve`). Tests: `TestN58_DoneBeforeHandover`,
  `TestN58_ReadyDeclaresRPID`.

### N59. A passkey addition that needs a recent passkey sign-in (§4.10, §4.10.1, §3.2.1)

§4.10 says that a registration on a signed-in connection adds the passkey to
that account. apron-go/10 adds a rule of its own: adding a passkey to an
account that has one needs a passkey sign-in as that account on the same
connection within the last five minutes, so that a stolen session token
cannot add a passkey (its SERVER.md, "Managing passkeys"). A token sign-in
does not count. Otherwise the finish is `denied` with
`data: {"reauthenticate": true}`. The spec names no such `data`, and a
client cannot ask beforehand whether the account has a passkey.

- Observed on a local apron-go/10 (aprond at its last v10 commit, default
  settings), 2026-12-02: `login --register` with a stored token account
  that had a passkey was refused at the finish, after the browser had made
  the new passkey; the browser's password manager may keep it, unused.
- Observed on a local apron-go/11 (aprond at `b9ca7aa`), 2026-12-28: the
  same refusal at the finish. `TestBrowserPasskeys` (build tag `browser`)
  runs both kinds of addition against it, with its page in Chrome.
- Question 1: should the spec name this refusal (for example a `data` key,
  as `retry_after` is named), and let a client know before the ceremony
  that a passkey sign-in is needed, so that no passkey is made in vain?
- Question 2: what is a `login` finish as the same user on a connection
  that is already signed in? §3.2.2 defines a sign-in only as the first one
  or one as another user, and §4.10 leaves "who can authenticate again" to
  policy. Does its `token` replace the connection's token? Observed on a
  local apron-go/10, 2026-12-02: yes, and the old token stops working. A
  hand run with a build that kept that token in memory, and stopped before
  the end, was left with a dead stored token; hence the interim rule to
  store it at once.
- Not detected: a `reauthenticate` refusal at the begin instead of the
  finish (it is an ordinary refused begin). apron-go/10 refuses at the
  finish.
- Interim (owner's decision, 2026-12-02): the stored account notes
  `passkey: true` when this client signed in to it with a passkey or added
  one; the note is dropped when the identity changes. An addition to such
  an account starts with a passkey sign-in on the same connection, then
  registers (two links). For another account the addition goes ahead; a
  `denied` with `data.reauthenticate` brings a passkey sign-in on the same
  connection and the registration once more, with a warning that the
  browser may keep an unused passkey. A second refusal ends the sign-in,
  unless the connection was replaced (a redial) since the passkey sign-in:
  the new connection holds only the token's sign-in, so the passkey sign-in
  runs once more there: at most once per connection, and three times in
  all. A passkey sign-in that cannot start (refused, no page) goes on to
  the registration; a cancel quits (V-UX-1). A redial that finds another
  user's account stored ends the run before anything is added.
  The passkey sign-in's token is stored at once, with the note (§3.2.1,
  S-M5): a cancel key or a signal while it waits for the token lock is said
  (`The new token is being saved: ...`), the token is stored, and then the run
  ends cancelled before the new passkey's link; after the server added the
  passkey, a cancel key during its store is said (`The passkey was added; ...`)
  and the store finishes (the user, 2026-12-20). A `SIGINT` is such a
  press too (2026-12-25). A press that came before a `reauthenticate`
  refusal is handled cancels at once: the refusal is not said and no begin
  is sent. When one of these two saves fails after a press or the end, its
  error is shown, not `sign-in cancelled`; a failed save of the token that
  the sign-in with the stored one returned says `sign-in cancelled`, then
  that a new token was lost. No signal is held back once the first save
  has ended. A passkey sign-in as another user ends it before anything is
  added. A token sign-in as the same user keeps the note.
- Code: `internal/signin/signin.go` (`add`, `round`, `reauthenticate`),
  `internal/signin/finish.go` (`notePasskey`, `saveAccount`),
  `internal/auth/store.go`
  (`Account.Passkey`, `Grant.Signed`), `internal/proto/frame.go`
  (`Error.DataInto`). Tests: `TestN59_AddToPasskeyAccountSignsInFirst`,
  `TestN59_AddReauthenticateSignsInAndAddsAgain`,
  `TestN59_AddReauthenticateOnce`, `TestN59_PasskeySignInRemembered`,
  `TestN59_PasskeyKeptForSameUser`, `TestN59_SavingSameUserKeepsPasskey`,
  `TestN59_SignInTokenStoredBeforeRegister`,
  `TestN59_RedialAfterSignInSignsInAgain`, `TestN59_SignInBeginRefusedGoesOn`,
  `TestN59_PlainSignInReauthenticateIsRefusal`,
  `TestN59_LoginTokenSameUserKeepsNote`, `TestN59_NotePasskeyAccountChanged`,
  `TestN59_RedialOtherUserAddsNothing`, `TestN59_CancelDuringSignInBeginQuits`,
  `TestN59_RefusalAfterRedialAfterRefusal`,
  `TestN59_RegisterCancelKeyDuringLockWait`,
  `TestLoginRegisterFinishKeptAfterCancelKey`,
  `TestN59_RegisterSavingLineOnce`, `TestN59_RegisterSignalDuringLockWait`,
  `TestN59_PressBeforeRefusalCancels`, `TestN59_SaveErrorShownAfterSIGINT`,
  `TestN59_SaveErrorShownAfterPress`, `TestN59_RedialLockWaitCancels`,
  `TestN59_PressAsOtherUserSignsIn`, `TestN59_NoHoldAtSecondLink`,
  `TestBrowserPasskeys` (build tag `browser`).

### N60. A signal for a planned restart, and where to reconnect (§1, §1.1, §3.1)

A server that restarts (a deploy) drops every connection. The spec gives
WebSocket close codes no meaning, and its only way to ask for a wait is an
id-less `retry_after` error (§1.1). It has no way to say "reconnect now,
nothing is wrong", or "reconnect there".

- Prior art: WebSocket close 1001 (going away), 1012 (service restart),
  1013 (try again later); Twitch EventSub `session_reconnect` with a
  `reconnect_url` (the client connects there before the old connection
  closes); Discord op 7 Reconnect with `resume_gateway_url`; Slack RTM
  `goodbye`.
- Question 1: may a client read 1001 and 1012 as a planned restart, and
  reconnect at once (with jitter) instead of backing off? And an id-less
  `retry_after: 0`?
- Question 2: should a server be able to name where to reconnect? Any such
  location must be the same host over `wss://`: the client sends its token
  there (§3.2.1), and apron-tui refuses redirects for that reason (S-M6).
- Observed, 2026-12-02: drops from the demo and from a friend's
  apron-go/10, both behind Cloudflare, with pings answered right before;
  one apron-go/10 drop was `write: broken pipe` after 58 minutes. No close
  code was seen yet (the close logging is newer). The conformance driver
  closes with 1012 ("conformance driver restart").
- Interim (docs/DESIGN.md §5.5): 1001, 1012, or an id-less `retry_after` of
  0 reconnects after a random 0–2 s, without counting as a failure, but
  only after a connection that reached `Live`, and only once until a
  connection stays `Live` for 30 s; otherwise the normal backoff runs, so
  a server that closes every new connection, or every connection soon
  after `Live`, is not dialed in a loop. 1013 takes the normal backoff. A `retry_after` of 0 is not clamped
  up to 1 s. No reconnect location is followed.
- Tests: `TestN60_PlannedRestartReconnectsAtOnce`,
  `TestN60_RetryAfterZeroReconnectsAtOnce`, `TestN60_PlannedBeforeLiveBacksOff`,
  `TestN60_RepeatedRestartBacksOff`,
  `TestN60_FailedWriteAfterRetryAfterZeroNoWait`.

### N61. How long an id-less `retry_after` applies (§1.1)

§1.1: after an id-less `retry_after` error the server MAY close the
connection, and "clients wait for the delay before they reconnect". It
need not close. The spec does not say whether the delay binds a later,
unrelated drop of the same connection (hours later), which of two such
errors counts, or whether a reconnect the user asks for (Ctrl+T,
`/reconnect`) may skip it.

- Question: does the delay count from the error, and does a user's explicit
  reconnect override it?
- Interim (docs/DESIGN.md §5.5): the delay counts from the error; when the
  connection ends, only what is left of it is waited. The latest error
  wins (a `retry_after: 0` after a `retry_after: 30` is a planned restart,
  N60). A `retry_after: 0` counts as a planned restart only for a close
  within 30 s of it. A reconnect the user asks for skips the wait: the
  user acted, as §1.1 asks after `denied`. Since M2.4d the status bar
  invites it during every wait with time left, a server's `retry_after`
  among them (`reconnecting in 30s · <title> · Server at capacity ·
  Ctrl+T now`, the error's message as the reason while its wait
  lasts), and `/reconnect` takes the same path. The user kept that
  hint after the M2.4d spec review asked (2026-12-12), rather than
  keeping only the key during a server's own wait. Every Closed end of
  the connection inside the wait keeps what is left of it (dial failures
  aside), not only a close: a failed request write, a timeout, an
  invalid or error reply, and the "not an Apron server" ends after a
  sign-in, each with its own Reason and the server's message in the
  status bar. A busy account lock (another apron-tui signing in) also
  waits what is left, but keeps its own message. A reply's own
  `retry_after` to `auth` or `room_list`: N157. `tail`, `check` and
  `login` print the wait to the second.
- Tests: `TestN61_RetryAfterExpires`, `TestN61_LatestRetryAfterWins`,
  `TestReconnectNow`, `TestReconnectCommand`, `TestStateBrief`,
  `TestStateBriefDeadWithinRetryAfter`, `TestN61_RetryAfterWaitOffersSkip`,
  `TestN61_FailedWriteWithinRetryAfterWaits`,
  `TestN61_FailedWriteAfterRetryAfterExpired`,
  `TestN61_OtherEndsWithinRetryAfterWait`,
  `TestN61_LockBusyWithinRetryAfterWait`,
  `TestN61_NotAnApronServerWithinRetryAfterWait`,
  `TestN61_NotAnApronServerBeforeSignInEnds`,
  `TestN61_EmptyErrorMessageStillSaysWhy`,
  `TestN61_TailRetryAfterWholeSeconds`,
  `TestN61_CheckRetryAfterWholeSeconds`,
  `TestN61_SignInDialRetryAfterWholeSeconds`.

### N62. A `denied` or `unsupported` reply to `room_list` after sign-in (§1.1, §4.2.1)

§1.1: "After `denied`, clients do not reconnect automatically." The
sentence sits under id-less errors; whether it covers a `denied` reply to
a request other than `auth`, such as the listing after sign-in, is not
said. A reconnect would sign in again and get the same answer (a guest a
new identity each time).

- Question: does `denied` in any reply stop automatic reconnects, or only
  an id-less one and the one to `auth`?
- Interim (docs/DESIGN.md §5.5): `denied` in reply to the listing after
  sign-in signs out, with no reconnect. `unsupported` goes live without a
  listing, as a server without `rooms` (§6.7). Other errors reconnect with
  backoff; a `retry_after` there is the least wait. Going live without a
  listing also ends `/add-server`'s wait for the new server's first room
  (M2.3f): rooms that come later do not take the view. `tail` says what
  such a connection leaves out (Design §8.12): after each reconnect on a
  server with `history`, `this server refused the room list; messages sent
  while disconnected are not loaded`, and with `--resume`, once, `this
  server refused the room list; --resume prints from now`. One case stays
  silent: a listing again on the same connection that is refused while the
  recoveries of a reconnect still run drops them, and `tail`'s events do
  not say whether any messages were left to load.
- Tests: `TestN62_RoomListDeniedSignsOut`,
  `TestN62_AddServerFollowsOnlyFirstList`,
  `TestN62_UnsupportedListingUntracksRooms` (unsupported: the last
  connection's rooms stay, direct, in the RoomList before Live),
  `TestN62_JoinLeaveSentWithoutListing` (M3.1d1: those rows do not say
  which rooms are joined, so a join or leave is sent unchecked and the
  server decides; found by its second code review),
  `TestN62_TailRefusedListSaysNotLoaded`,
  `TestN62_TailRefusedListOverServer` (over a real session),
  `TestN62_RefusedRelistingAllDirectSendsList` (a listing again refused on
  a live connection: one RoomList that is not listed, before Live).

### N63. Where `tail` starts a room without a saved position (§4.3.5 step 3)

§4.3.5 step 3 gives a client without a checkpoint two starts: page forward
from the bound, or load the newest page with older ones on demand. Both
print old messages: `tail` would print up to a page of each room's history
on every start, or all of it, before the first live message. Design §8.12
says that without `--resume` only live messages print.

- Question: none for the spec; a choice of ours, which the user made
  (2026-12-02).
- Interim (Design §6.4, §8.12): `tail` starts such a room at its head `H`,
  with no request: the tip is the empty `[H+1, H]`, and only what comes
  after it prints. Later reconnects fill forward from `C + 1`, so nothing
  sent while `tail` was disconnected is skipped. A room cleared for a moved
  floor prints what the server kept, from the floor (N20). With `--resume`
  (M2.1c), a room without a saved position starts the same way, with the
  line `no saved position for #room; printing from now`.
- M2.1d2: when such a room's buffer overflows before its recovery starts
  (Design §6.3, V-P-4), the dropped records came after the start. The
  recovery pages forward from the least of them to the head, so they still
  print.
- Tests: `TestN63_StartAtHeadNoRequest`, `TestVP4_OverflowAtHeadPagesDropped`.

### N64. Order of live records across kinds (§3.5.3, §4.2.3, §4.7)

§3.5.3 promises ascending `log_id` per room for message snapshots. I2b and
the fixture profile ("each live record moves C") assume one ascending
sequence across all of a room's live records: snapshots, reactions (§4.7),
memberships, and room records in `room_update` (§4.2.3). Only the wire
fixtures' README says so.

- Question: are all of a room's live records, of every kind, delivered in
  ascending `log_id` on one connection?
- Interim: yes. Every live record moves `C` (Design §6.3).
- Test: `TestReactionsAndMembershipsMoveC`.

### N65. `retry_after` on `history` during a recovery or a page load (§1.1, §4.3.5)

Neither section says what a recovering room does while it waits. The
fixture profile applies the pages so far and the buffer, is not failed, and
asks again by itself. Waiting while buffering hides the room's live records
for up to an hour (the clamp, Design §5.5).

- Question: none for the spec; a choice of ours, which the user made
  (2026-12-02).
- Interim (Design §6.5): a wait up to 5 s keeps the room buffering and
  repeats the request with the same `id` (§1.2). A longer wait applies the
  buffer, marks the room failed with the delay (`tail`: `the server delayed
  the messages sent while disconnected; catching up in 30s`), shows live
  records, ignores frames and Retry until the wait is over, then recovers
  from `C`. A long wait ends early with its connection (N95) and at an
  identity change (Design §5.7): the room then recovers at once. A fourth
  `retry_after` in a row on one connection fails the room. A failure after a
  reported delay is reported too.
- M2.1d2: a buffer overflow during a short wait (Design §6.3) restarts the
  recovery when the wait is over, with a new request under a new `id`: the
  old `id` belongs to other params (§1.2).
- M2.4a1, page loads (`LoadOlder`, `LoadNewer`, `LoadGap`, step 7; the
  user's decision B2, 2026-12-10; Design §6.5): the room is live and stays
  so. A wait up to 5 s sends the same request again with the same `id`
  (N152: another request, with a new `id`, when the memory limit turned the
  load meanwhile); a longer one, or the fourth `retry_after` in a row for
  the room's loads, fails the load with the wait (`try again in 12s`).
  Nothing retries on a timer: the next ask of the row loads again. The room
  remembers when the wait ends: an ask of the room before then is held, as
  B3 holds one, and sent when the wait ends, not before; a newer ask
  replaces it, B3's drops apply, and a disconnect keeps it held. Until then,
  with no ask held, the room's view keeps the failure, with when the wait
  ends (`RetryAt`, zero once it is over) (the user's addition to B2,
  2026-12-10; a held ask shows instead since M2.4a2, below). Any other reply
  (an error, an invalid page) or no reply ends the row; a long wait counts
  in it (review fix). A load held over a disconnect or a recovery (B3) is a
  new operation, sent under a new `id`, not a retry of the old request (spec
  review): §1.2's "a retry SHOULD keep the same id ... also across
  reconnects" is for a retry, and a held load is made again from the
  segments when the room is live, with params that may differ (the segment
  moved, or the limit halved, N13), and the same `id` with other params
  would be `invalid_params`. `history` is a read without effect (§4.3), so a
  new `id` repeats nothing.
- Tests: `TestN65_ShortRetryAfterWaitsAndRepeats`,
  `TestN65_LongRetryAfterShowsLiveThenRecovers`, `TestN65_ManyWaitsFail`,
  `TestVP4_OverflowDuringWaitTakesNewID`, `TestN65_PageLoadRetryAfter`,
  `TestN65_PageLoadErrorEndsRow`, `TestN65_HeldPageLoadTakesNewID`,
  `TestN65_PageLoadHeldUntilWaitEnds`, `TestN65_AskHeldThroughWaitShowsAsLoad`,
  `TestN65_LoadAheadNeverRetriesFailedRow`,
  `TestN65_LongWaitEndsWithConnectionAndIdentity`,
  `TestN65_PageLoadSegmentGoneInWait`.
- M2.4a2 (the user's decision B8, 2026-12-10): during the wait after a
  page load of the room failed on `retry_after`, the user's or step 7's,
  an ask held until the wait ends shows in the room's view as that load,
  not failed, with when it is sent (`RetryAt`), in preference to the
  earlier failure; the gap or older row reads `loading … in 12s (the
  server asked to wait)`. With no ask held, the failure shows with its
  wait (`try again in 12s`). How the client holds and sends the ask is
  unchanged.
- M2.4a3 (the user's decision B7, 2026-12-10): the pane's load ahead
  never asks again for a row whose page failed, with or without a wait:
  only `Enter` on it or a move onto it does, and the client holds that ask
  until the wait ends; nothing retries on a timer. The pane remembers the
  failed row while the room is in view, also once another load replaced
  the failure in the view; a view sent before the session took the ask
  again, still showing the old failure, does not make it failed again
  (`TestN65_LoadAheadNeverRetriesFailedRow`, `TestAheadAfterFailure`,
  `TestAheadRetryNotFailedByOldView`).

### N66. Live delivery of a move (§4.3.1, §3.5.3)

A move puts the snapshot in both rooms' logs (§4.3.1), but it is delivered
once, with the destination `room_id` and `prev_room_id`.

- Questions: does a connection that sees only the source room get the
  snapshot? May the source room's checkpoint move on it?
- Interim: yes to both. The snapshot applies at once even when the
  destination buffers, and its `log_id` counts for both rooms; the
  buffered copy applies again as a no-op (Design §6.3). Known limit: if
  the destination resets (N3) in between, the copy applies as new and
  `tail` prints the message twice. The same for a destination that waits
  for a row (`tail --resume`, a joined room with a saved position and no
  row; docs/DESIGN.md §6.4): the move applies and prints, since the room
  it left must see it, and the waiting room prints it again if the store
  dropped it before the room got its row. A repeat, never a skip.
- Tests: `TestN66_MoveIntoBufferingRoomApplies`,
  `TestN66_MovedIntoWaitingRoomPrints`.

### N67. A checkpoint during a forward fill (§4.3.5, §4.3.2)

§4.3.5 step 3 pages forward from `C + 1` until `more: false`, and step 4
says "the checkpoint is now H". Nothing says whether C may move before
that.

- Question: may a client advance its checkpoint to a page's
  `last_log_id` once the page is applied, before the recovery completes?
- Interim: yes (Design §6.1, I2d). The room is complete up to
  `last_log_id` by §4.3.2 alone: the slice runs forward without a hole from
  the oldest change at or after `after`, and its bounds describe it before
  compaction (§4.3.4: a compacted page gives the same final state). A page
  whose bound passed `after` (overtaken) is not applied. A `tail --resume`
  stopped during a long catch-up then resumes at the next page, and a
  failure after some pages keeps them.
- The fixtures' profile does the same in two places: after a `retry_after`
  refusal, C becomes "the position before the refused page's `after`, as
  far as its pages reached", and a thread's T "advances to each page's
  `last_log_id`". It differs on a failure, where it "leaves C unchanged"
  and rebuilds; Design §6.8 already resumes from C after a failure, and that
  C now includes the pages applied. No fixture asserts C between pages.
- Tests: `TestN67_CheckpointMovesPageByPage`, `TestResumeProperty`.

### N68. What `tail --resume` saves (ours)

Two cases the spec leaves to the client:

- With `--room`, `tail` still recovers every joined room, but prints one.
  Interim: only the printed room's checkpoint is saved; the others keep
  their saved values (unless the 4 MiB limit of N139 drops them), so a
  later run without `--room` prints what they got meanwhile.
- An account that is not stored (`--token`, `--token-stdin`,
  `$APRON_TOKEN`) is usually the same user on every run. Interim: it reads
  and writes the tail file, which holds positions, never credentials. `--guest`
  without `--save` is a new identity each run, so `--resume` with it is a
  usage error (exit 2). A guest that the server gives no token is new on
  every run even with `--save` (decision D1): `tail` says so and saves
  nothing, so the file does not collect one entry per run. Found in the
  rex hand check on a local apron-go/11, whose guests get no token.
- Limit: an invite token (Appendix B.3, §3.2.1) given without `--save`
  makes a new identity on each use. Such a run never resumes and adds one
  entry per run; nothing resumes wrongly, since positions are keyed by
  `user_id`. `--save` stores the token the invite returns, after which
  runs are the same user.
- Tests: `TestN68_TokenResumesAcrossRestart`, `TestN68_RoomSavesOnlyThatRoom`,
  `TestN68_GuestAndNameUsage`, `TestN68_TokenlessGuestSavesNothing`,
  `TestN68_GuestWithTokenSaves`.

### N69. A failed room's evicted messages print again in `tail` (ours)

A room whose recovery failed keeps `C`, and its live messages apply and
print. Eviction (Design §4.6) bounds them: past 5 000 messages, or the byte
budget, it drops the oldest above `C`, which lie in no segment. The next
recovery (a room record frame or a reconnect) pages from `C + 1`, brings
them back, and `tail` prints them a second time. Found in the M2.1d2 spec
review.

- Question: none for the spec; a choice of ours, which the user made
  (2026-12-02).
- Interim: a documented limit of `tail` (Design §8). It needs a failed
  recovery and more than 5 000 live messages in that room before the next
  one; it duplicates, it never loses. Keeping every message above `C` in a
  failed room would grow memory without bound on the Pi; skipping reprints
  in `tail` would not cover a reconnect. A room that failed as too large
  (N13) is not retried in the run, so it never reprints.
- Test: `TestN69_FailedRoomEvictsAboveC` (eviction drops the oldest
  messages above `C` of a failed room, and `C` stays).

### N70. `old` in the user's own `user` notification (§3.3.1, §3.3.3)

§3.3.3 sends `you` to the user's own connections and `new` with `old` for a
`user_id` change "to others who share a room with the user". Its example of
a `user_id` change carries `new` and `old`, not `you`. So it is unclear
whether the user's own connections learn that the change is the same
account (`old`), and whether they may get `new` + `old` instead of `you`.
The difference matters for saved positions: the same account keeps what it
was shown; another account was shown nothing.

- Question: does a `you` with a new `user_id` carry `old` when it is the
  same account? May the user's own connections get `new` + `old` (no `you`)
  for their own change?
- Interim: a `you` with another `user_id`, or a `new` + `old` whose `old`
  names this connection's `user_id`, changes the identity (Design §5.7).
  When `old` names the previous `user_id`, the new one takes its positions,
  unless it has its own; `tail` says "the server changed this account's
  user id". Without `old`, nothing is copied, and `tail` says "no longer
  signed in as". The stored account keeps the old `user_id` until the next
  sign-in saves the new one.
- Observed (source, apron-server-go `3b08304`, apron-go/11, 2026-12-02): the
  user's own connections get `you`, the whole object when the `user_id`
  changes, and never `old`; connections of others get `new` + `old`. So on
  apron-go nothing is copied: the rooms recover from where they are, and
  their next checkpoints are saved under the new `user_id`. Not run.
- Where rooms resume after any change of identity (spec 3.3.3 says only
  "derive per-user state again"): from the new user's saved position when
  it has one (what it printed in an earlier run may then print again,
  never less), else from where this process is, since every record up to
  that `C` was printed (I3). The same as a reconnect with a new identity.
- Tests: `TestN70_SameAccountCopiesPositions`,
  `TestN70_OwnPositionsNotReplaced`, `TestN70_TailCopiesPositionsToNewUserID`,
  `TestN70_TailNewUserIDIsLive` (the new id's positions stay longest, N139).
- D-M1 of the M2 design review (2026-12-16): in the UI the session copies
  the saved entry (read cursors, checkpoints, `active_room`) before it
  tells the change, so the new user_id's rooms settle from it (N132
  closed). Tests: `TestN70_SameAccountCopiesSavedReads`,
  `TestN70_StateCopiesEntryToNewUserID`. When the new user_id has an
  entry already, nothing is copied: the old user_id's cursors of this run
  are kept in memory for the connection but not written under the new one
  (as before D-M1; found by the spec review). A guest without a token
  that becomes an account this way still saves nothing for the rest of
  the connection (interim; looked at again with M3 built, 2026-12-28:
  kept). A Read the UI makes names
  the user_id it acts as; the session applies one made as an earlier
  user_id of the same account, also after a reconnect, and drops one of
  another account (found by the spec review). Test:
  `TestN70_FormerUserIDReadsApply`.
- Slice M3.8a1 (brief B6; decided by the user, 2026-12-22, after the spec
  review): a read cursor the server sends (§4.6) is yours only under the
  current user_id; one under an earlier user_id of the account changes
  nothing. Activity is not logged, so after the change a server sends
  yours under the new user_id, and §3.3.3 does not say that the old one
  is never given to another user, whose cursor would then move your `R`.
  Test: `TestN70_ServerCursorOfFormerUserID`.
- M2.3e (2026-12-09): the same account under a new `user_id` keeps its
  input history too, merged per room with the new one's (Design §8.3).
  Test: `TestN70_SameAccountKeepsInputHistory`.

### N71. The removal of the user's own account (§3.3.3)

"A `new` of `{}` with `old` instead means that the server removed the
account of `old.user_id` and its records. Clients forget the user and the
user's records." When `old` is the connection's own user, the spec does not
say what the connection does next: the server may close it, or keep it open
with no identity.

- Question: none for the spec; a choice of ours (the user's, 2026-12-02).
- Interim: only a `new` that is exactly `{}` counts; any other `new`
  without a `user_id` is ignored. The session ends signed out with "your
  account was removed by the server", and does not reconnect: a sign-in would fail, or make a new
  account. `tail --resume` forgets the account's saved positions. The stored
  token stays until `logout`, and `tail` says so; a later run sends it, and
  the server is expected to deny it, which ends that run with how to sign
  in.
  Another account's removal (forget its records in the panes) belongs to the
  message pane's state rows (M2.2e, Design §12 M2).
- Tests: `TestN71_AccountRemovedSignsOut`, `TestN71_TailAccountRemoved`.

### N72. The bound of a `history` page without `room_id` (§4.3, §4.3.3)

§4.3.3: "Without `room_id`, the effective lower bound is that of the
server's log." It does not say whether that bound is also each room's: a
room's own log may still be readable below it. A client that raises every
room's floor to it would trim rows it shows and, for a live room, treat
history between `C` and that bound as discarded and skip it.

- Question: does the bound of a page without `room_id` bound each room's
  log, or only the merged log?
- Interim: it bounds nothing but that page. The probe (N6) raises no
  room's floor; each room's own floor comes from its own records and pages.
  (`store.ApplyHistory` without `room_id` still raises every floor; nothing
  calls it that way now.)
- Test: `TestN6_ProbeFindsRooms` (the floor of a room on the page stays 0).

### N73. A reply in flight across a `server` frame or an identity change (§1.1, §3.1, §3.3.3)

A reply answers the request as the server saw it when it answered. A
`server` frame that adds `history`, or a `user` notification that changes
the identity, can arrive while a `room_list` is in flight; nothing says
whether the reply reflects the state before or after. A listing from
before `history` lacks `latest_log_id`, so a room would start from an empty
tip and page through its whole backlog; a listing of the previous identity
drops the new identity's rooms and their saved positions.

- Question: does a reply that arrives after a `server` frame or a `user`
  notification reflect the state that frame announced?
- Interim: it is not applied. The listing in flight is forgotten and
  `room_list` is sent again at once (Design §5.6, §5.7). A history request
  without `room_id` in flight is dropped too (N6).
- Tests: `TestN73_HistoryAppearsDuringListing`,
  `TestN73_IdentityChangeDuringListing`, `TestRelistUnsupportedUntracks`.

### N74. Does removing an account erase what it wrote? (§3.3.3)

"A `new` of `{}` with `old` instead means that the server removed the
account of `old.user_id` and its records. Clients forget the user and the
user's records." So a removal always erases the user's messages, reactions
and other records for everyone. Other people's replies then lose what they
answered, and history people have read changes under them. Some chat
systems keep a removed user's messages under a "deleted user" instead; the
spec offers no such choice.

- Question: should removing an account always erase what it wrote? Could
  the spec tell the two apart, so a server can remove an account and keep
  its messages shown under a "deleted user"?
- Interim: follow the spec and forget the records (N71). The message pane
  (M2.2e) shows the gap instead of closing it silently: one row such as
  "3 messages from a removed account" where they were, without their
  content, one row per run of them (the M2.2e mockup). A reply to one of
  them quotes "message unavailable". A run is what the pane shows in a
  row: any other row (a gap's too) ends it, and a message the pane does
  not show is not counted. Records of the removed account that arrive
  later on the same connection (a page sent before the removal) are
  ignored, whatever their kind: messages, reaction sets, memberships,
  member lists; their positions still count. For how long: N94. After a
  user_id change (N70) only messages and reactions under the removed
  `old.user_id` go; memberships and places in member lists go under the
  earlier ids linked to it too (N87; slice M4.4a1, N35). The same holds for
  what arrives later: under an earlier id, messages and reactions apply, and
  memberships, member lists and typing are ignored, until a user notification
  names that id as an account that exists, or a new connection (N94). A live
  join does not end it. The ids remembered are bounded by count and by bytes
  (docs/DESIGN.md §4.6): past that some are forgotten.
- Code: `internal/store/forget.go` (`ForgetUser`), `internal/client`
  (`userRemoved`, event `UserRemoved`), `internal/ui` (`RowRemoved`).
- Tests: `TestN74_ForgetUserLeavesARowPerRun`, `TestN74_ForgetUserMembers`,
  `TestN74_LaterRecordsOfEveryKindIgnored`, `TestN74_RunsAsShown`,
  `TestN74_ManyRunsKeepOtherRows`, `TestN74_EarlierIDsNoMembersLater`,
  `TestN74_EarlierIDsBounded`, `TestN74_RemovedIDsBytesBounded` (store),
  `TestN74_OtherAccountRemoved` (client), `TestN74_RemovedAccountRows` (pane);
  `FuzzForgetUser`.
- The member list (slice M4.4a4): a removed account is not among those who
  wrote, also under an earlier id, whose messages stay. After a new
  connection that id is a writer again, as its messages are. Test:
  `TestN74_RemovedNotAmongWrote`.
- The answer held for a room not joined (slice M4.4a5): an account removed
  before it came is not in it, and one removed later leaves it and its total,
  also when the removal names an id that still links to the entry's. It does
  not come back to that answer. Test: `TestN74_MemberAnswerRemoved`.

### N75. Markdown shown as written when it is long (§3.5.2, A.3)

goldmark, the parser in design §10.1, takes time that grows with the square
of the size for some shapes: 256 KiB of `*a_` takes over a minute, `[a](`
19 s, `>` 15 s (Mac, goldmark v1.8.7). A message may be that long.

- Question: may a client show `format: "markdown"` text unrendered? §3.5.2
  states its rules for "Clients that render CommonMark", and A.3 says how
  `text` renders is up to the client, so we read it as allowed.
- Interim: markdown over 8 KiB (`render.MaxMarkdownBytes`) is shown as
  plain text, as written: line breaks kept, HTML as text, URLs drawn as
  `sanitize.URL` gives them. So is markdown whose tables could have more
  than 16 384 cells (the most `|` on a line times the lines): goldmark pads
  every table row to the header's columns, and 8 KiB made 4 million cells
  and 470 MB. A reply quote follows its target's row. Parsing each block on
  its own is in docs/BACKLOG.md.
- Code: `internal/render` (`MaxMarkdownBytes`, `parseAsMarkdown`).
- Tests: `TestN75_LongMarkdownShownAsWritten`, `TestN75_HugeTableShownAsWritten`.

### N76. A `body.format` other than `plain` or `markdown` (§3.5)

§3.5 lists `"plain" | "markdown"` with `plain` as the default, and says
nothing of other values, which a later version could add.

- Question: how does a client show a format it does not know?
- Interim: as `plain`, the default: shown as written. `render` takes a
  `Markdown` flag; the message pane sets it only for `"markdown"`.
- Test: `TestN76_PaneFormatMapping`.

### N77. IDs that CommonMark emphasis consumes (A.3, §3.5.2, §3.5.5)

A.3 lets an ID start and end with `_` and says unknown IDs render as
written. In markdown text `@_bob_` is drawn `@bob` in italics, and
`@__init__` as `@init` in bold: CommonMark reads the underscores as
emphasis.

- Question: should composers escape such IDs in markdown, or should
  renderers keep A.3 IDs out of emphasis?
- Interim: CommonMark wins, as the spec's markdown rule says. Mentions are
  found in `body.mentions` (§3.5.5), not the drawn text, so the highlighting
  of M3 must not rely on what is drawn.
- Tests: `TestN77_IDsFollowCommonMark`.

### N78. Which form of "the server's address" is shown, and where (§3.1)

§3.1: "Without [`title`], clients show the server's address", and
"Clients SHOULD show the server's address with `title` where the user signs
in or picks a server." It does not say whether the address is the whole URL
(`wss://chat.example/ws`) or the host, or whether a sidebar that is always
on screen counts as a place where the user picks a server. A title is
server data, so a server can take another's title; the address is what
tells them apart.

- Question: is the host enough, or the whole URL (two servers on one host
  differ only by path or scheme)? And does a permanent server list need
  the address next to every title?
- Interim, as the web client does (apron-web `serverLabel` and
  `SidebarHead`; the user's call, 2026-12-03): without a title, the
  server's name is its host and path, without the scheme or a trailing
  `/` (`scene.example/piper`), since servers can share a host. The path
  stays percent-encoded, as `URL.pathname` is, so a look-alike letter
  shows as `%XX`. With a
  title, its host (and a port that is not the default) always shows too,
  since a title can be copied: under it in both sidebars (cut with …),
  after it in the header without a sidebar, and in parentheses after it
  in `/add-server`'s `already listed` notice (`<title> (<host>)`;
  fix-already-listed-host). That notice is fitted each time the status
  bar is drawn, so that the host shows (fix-already-listed-long-title;
  the title gives way, the user, 2026-12-21): a title that does not fit
  whole is cut at its end to what the host and the words leave, and left
  out, with the parentheses, where fewer than 8 cells are left for it
  (`<host> is already listed`). Only a host that does not fit beside the
  words alone is cut, from the left, to 8 cells at least; in less room
  the words are cut. An untitled server is named as in the header: host
  and path where they fit beside the words, else its host alone. The key
  hint does not show beside a notice fitted this way, and beside an open
  question the notice shows whole or not at all. The whole address
  is in the switcher (M2.2c), on the sign-in screen (M2.3; without its
  query since fix-address-secret-query-labels) and in the server
  panel's `Address` row (M2.4e1, without its query), which meets the
  SHOULD where the user picks or signs in. Interim reading: the address
  without its query still meets it, since the scheme, host and path are
  what a copycat cannot share (§5.3); two addresses that differ only by
  query show alike, as below. A host too long for its room
  is cut from the left (`…attacker.net`), however long (not first cut at
  Ident's 64 cells): its end is the part a copycat cannot share. In the
  header the host has the room before the title. An untitled server's
  host and path show when they fit; else its host alone, cut the same
  way.
  In the short label of an Apron link (M3.10f, `docs/briefs/M3.10f.md`) a
  server is its title alone, cut at 24 cells, without its host unless the
  title could pass for another listed server: it has the same collision key
  as the other's name, contains the other's host, in ASCII as it is stored
  or in Unicode (`bücher.example`), or has an opening parenthesis (the user,
  2026-12-23). Then the host follows in parentheses, with the path when
  the other's host is the same. The label only says where a link leads:
  `o` shows the address and the host. An untitled server's host and
  path, and a host after a title, are cut from the left at 24 cells.
  As in the web client, two addresses that differ only by scheme, query
  or a trailing `/` show the same name; servers.toml rarely lists such a
  pair, and the switcher shows the whole address.
  The CLI's lines (`tail`, `login`, `logout`, `check`, the ws:// question)
  and the UI's own (its ws:// questions) show an address without its
  query too, and a command printed to copy shows `?…` in its place, with
  a note once per run. In the UI the note shows once in each sign-in's
  pane, and in the status bar beside the command (decided with the
  user, 2026-12-16, over the brief's once per process: each sign-in's
  pane is new)
  (`TestLoginHidesAddressQuery`, `TestSignInNotesHideAddressQuery`,
  `TestAddServerHidesAddressQuery`; fix-address-secret-query-labels).
  The server log names an untitled server by its whole address without
  the query, in the `server:` line and the other-version warning, while
  the panel's first row and the status bar use the name above (M2.4e1,
  decided with the user on the slice's brief).
- Tests: `TestN78_HostShownWithTitle`, `TestN78_HostCutFromTheLeft`,
  `TestN78_StatusBarKeepsTheHostsEnd`, `TestLoginHidesAddressQuery`,
  `TestSignInNotesHideAddressQuery`, `TestAddServerHidesAddressQuery`; the
  server panel's forms:
  `TestServerPanelHidesQuery`, `TestServerPanelUntitled`,
  `TestServerLogUntitled`; the `already listed` notice:
  `TestAddServerAlreadyListedNamesHost`,
  `TestAddServerAlreadyListedSameTitle`,
  `TestAddServerAlreadyListedHostForms`,
  `TestN78_AlreadyListedKeepsTheHost`, `TestN78_AlreadyListedEdges`,
  `TestN78_AlreadyListedFittedAtEachDraw`,
  `TestN78_AlreadyListedHostileAtEachWidth`,
  `TestN78_AlreadyListedChangesNothingElse`,
  `TestN78_AlreadyListedWidthProperty`,
  `TestAddServerListedNarrowGolden`; a short label:
  `TestN78_LabelNamesServer`, `TestLabelServers`, `FuzzLabelNames`.

### N79. A listed server the UI cannot connect (design §5.2, §7.1, §7.7)

The UI starts a session for every server in `servers.toml` with a stored
account. Some cannot start: a `ws://` address of another machine (saved by
`login` or `tail --save` after a yes, or with `--insecure`) needs the user's
yes or `--insecure` (design §5.2 step 1), which the UI cannot get yet; an `account.json` written by a
newer version is refused (§7.7); `client.New` may refuse a config. M2.2b
first stopped the whole UI for any of them.

- Question (ours): should the UI connect such a server, refuse to start, or
  start without it?
- Interim: start without it. The server is listed as `not connected`, the
  status bar gives the reason, and the other servers connect as usual.
  Two entries that normalize to one address get one session. An entry
  that is not a valid address (or has none) is listed the same way, in
  file order, with no session: shown without its query, and with `…@`
  (U+2026, then `@`) in place of a user name or password (`(no address)`
  for an empty one), with the problem
  `servers.toml: <entry>: <error>` as `check` words it; entries shown
  alike are one row (the user, 2026-12-15). What follows the first `#`
  shows as `…` (`#…`), since a pasted sign-in or invite link has its token
  there, and a `#` with nothing after it shows as `#` (the user,
  2026-12-28); so entries that differ only there are one row, and
  `servers` and `check` print a line for each. The other rules are decided
  on the whole entry, before the `#` is cut. A shown entry is never an address
  `addr.Normalize` returns, so a valid entry of the same server is its own
  row and `/add-server` never matches a bad row (the user, 2026-12-15). An entry
  in which any part may be a user name, password or query (which part is
  its host is not known, as when a `?` or `#` comes right after the host
  and an `@` anywhere after that, or an @ is left outside its query) shows
  as `(address hidden)` (the user, 2026-12-15, keeping the fix's interim
  answer; the rule's home is `entryShown`, `cmd/apron-tui/ui.go`). An
  entry refused for its query alone (a control character in it) shows as
  `(address hidden)` too when it is, without the query, an address as
  `addr.Normalize` returns it. A row shown with `…@` does not parse as a URL
  (Go refuses a non-ASCII user name), so its sidebar name is the whole
  shown entry, not host and path. The `…` is drawn as it is, also under
  the ASCII locale.
- Decided (the user, 2026-12-03), for a `ws://` address of another
  machine: the client stops and asks "Insecure connection to <server>. Do
  you wish to continue? [y/N]", defaulting to no. A yes holds for that
  run only (the user, 2026-12-03: `tail` reconnects without asking again)
  and is never saved. `--insecure` is for development:
  it answers yes ahead of time. With no terminal to ask on, and without
  the flag, the answer is no and the command fails with the reason.
  `login` and `tail` ask (`cmd/apron-tui/insecure.go`): a line, ended by
  Enter, in the terminal's usual mode, so no key of the answer is left for
  login's next question (unlike "Replace it?", which takes one key in raw
  mode). `y` or `yes` is yes; Enter alone or anything else is no. Input
  typed before the question is dropped first. Both stdin and stderr must be
  terminals (the question is shown on stderr). A no exits 1, no terminal
  exits 2 (as for a refused address); a signal while asking is a cancel. One yes holds for the whole run: `tail`
  reconnects without asking again. The UI asks from M2.3d2, as a
  confirm question in its status bar: before a sign-in to such an
  address (`insecure connection to <addr>: sign in? y/N`), and at the
  start for each such server listed with an account (`…: connect? y/N`),
  one at a time, in file order, every run, after any question already
  open. A yes holds for the run and is passed to the sign-in, not as a
  flag: `login` does not ask again and prints `login: insecure
  connection to <addr>: …`, naming no `--insecure`; a no leaves the server
  `not connected`, with why (`insecure connection (ws:// to another
  machine)`). A no is not remembered: a later sign-in to it asks again,
  so the reason makes no claim about the rest of the run (the user,
  2026-12-09). A listed server said yes to at
  the start that later ends `signed out` signs in again from its row
  without the question (the yes holds for the run); the welcome screen
  asks at every Enter, as nothing is listed yet. A paste while the
  question is open is left out, also on the welcome screen, so the
  address on screen is the one a yes signs in to. The question ignores
  keys for its first 500 ms, also when it opens right after the answer
  to the one before, so a key typed before it showed does not answer it
  (the user, 2026-12-09); `/add-server`'s questions do too. From
  M2.3f, `/add-server <address>` in the input asks too: for a new such
  address, `…: sign in? y/N` first, its yes holding for the run (also
  after a sign-in that failed or was cancelled) and its no in the status
  bar, not remembered (a later `/add-server` asks again); for a listed
  server refused by a no, `…: connect? y/N` again, a yes connecting it
  with its stored account; and for one whose start-up question still
  waits behind another question, that question at once, taken out of
  the queue. The welcome screen says
  `connects to <addr>, not encrypted` under such an address.
  `check` (2026-12-05) asks as `tail` does, though it sends no token:
  what it prints could be forged on the way. With several addresses, one
  that is refused or not asked about is skipped, and the next is checked;
  the exit code is the worst one.
  (The web client connects any `ws://` address and leaves the blocking
  to the browser, which refuses `ws://` from an https page; a terminal
  has no such guard.)
- Tests: `TestN79_OneServerDoesNotStopTheUI`, `TestN79_InvalidEntryListed`,
  `TestN79_BadEntryShown`, `TestN79_BadEntryDoesNotHideAServer`,
  `TestN79_BadEntryNeverEqualsNormalized`, `TestN79_QueryOnlyFaultIsHidden`,
  `TestListedLinkHidesToken`, `TestN79_ListedLinksDifferingAfterHash`,
  `TestN79_AddServerNeverMatchesABadRow`,
  `TestN79_OnlyBadEntriesOpenTheUI`,
  `TestN79_InvalidEntryTextIsSanitized`, `TestN79_InvalidEntryGolden`,
  `TestServerStates`,
  `TestN79_TailAsksBeforeInsecure`, `TestN79_TailInsecureWithoutAsking`,
  `TestN79_AskedEveryRun`, `TestN79_LoginAsksBeforeInsecure`,
  `TestN79_NotAskedUnseen`, `TestN79_CommandsNotAskedUnseen`,
  `TestN79_CancelledWhileAsking`, `TestN79_NotConnectedNotice` (M2.2e: the
  pane says why once, as an `apron-tui` notice in the room in view, or in
  the middle of the pane when there is no room),
  `TestN79_CheckAsksBeforeInsecure`, `TestN79_CheckInsecureWithoutAsking`,
  `TestN79_CheckSkipsInsecureGoesOn`, `TestN79_UIAsksBeforeSignIn`,
  `TestN79_UIAsksAtStart`, `TestN79_UIAskWaitsForOtherQuestion`,
  `TestN79_UIConnectAfterYes`,
  `TestN79_UISignInNamesNoFlag` (the UI's yes prints a plain risk line, no
  `--insecure`), `TestN79_UIYesLine`, `TestN79_UIYesDials`,
  `TestN79_FlagLineWinsOverUIYes`, `TestN79_UIYesHoldsForRun`,
  `TestN79_UIPasteWhileAskingLeavesAddress`,
  `TestN79_UIQuestionIgnoresEarlyKeys`, `TestN79_UIQuestionCtrlCQuitsWhileSettling`,
  `TestN79_UINoAsksAgain`;
  `TestN79_AddServerInsecureAsks`, `TestN79_AddServerInsecureYesHolds`,
  `TestN79_AddServerAsksAgain`, `TestN79_AddServerAsksQueuedNow`,
  `TestN79_AddServerQuestionsSettle` (M2.3f);
  `TestN79_ProblemBeforeStateReason` (M2.4d: the problem before the
  reason of a waiting, signed out or disconnected server).

### N80. A thread whose parent is not joined, is a thread, is not a valid id, or is the room itself (§4.2, §4.2.1, §4.2.2, §4.2.4)

`room_list`'s `joined` holds "joined rooms at all depths", and users join a
thread like any room, so a joined thread's parent need not be joined.
`parent_room_id` "MUST refer to an existing visible room", but nothing
limits the depth, and a client may still receive one that is not a valid
id or names the room itself. The spec does not say whether leaving a
parent leaves its threads, nor how to show a thread without its parent.

- Question (upstream): may a joined thread's parent be unjoined, or a
  thread? Does leaving a room leave its threads?
- Interim (M2.2c): the sidebar lists such a thread as a room, by its own
  name, and nests only a thread whose parent is a joined room that is not
  itself a thread; a cycle puts both rooms at the top. A
  `parent_room_id` that is not a valid id, or the room's own, is shown as
  no parent. To the session every room with a `parent_room_id` is a thread:
  direct until opened (design §6.3), so none of these shows `…`.
- A new thread (M3.7a1, `/thread`): from a room with no parent, under
  it; from a thread, under the first room up its parents that has none,
  so apron-tui makes no thread of a thread. A parent it does not hold
  ends the walk and its ID is sent, for the server to judge; where the
  parents make a cycle, the direct parent of the thread in view.
- The switcher's threads (M3.7a3): `Ctrl+K` asks for those of the room a
  new thread would go under, by the same walk, an unjoined parent's ID
  included. A thread whose room is not joined shows by its own name alone,
  as in the `o` view (M3.10d), once `Enter` there opens it to read
  (M3.10j1), and in the short label of an Apron link (M3.10f).
- Mentions (M3.3a1, the user's OK, 2026-12-19): a public thread counts
  its direct parent's members for a mention, not a grandparent's; a
  parent the client does not hold counts no one.
- Tests: `TestN80_RoomsListedCarryParentAndPrivate`,
  `TestN80_ThreadWithoutJoinedParentIsARoom`,
  `TestN80_ThreadMentionsUseDirectParentOnly`, `TestN80_NewThreadParent`,
  `TestSwitchThreadsAsk`, `TestSwitchThreadsName`,
  `TestN80_LearnedThreadWithoutItsRoom`, `TestLabelRoomNames`.

### N81. An identity change on a server without `rooms` (§3.3.3, §3.4; design §5.7)

After an identity change the connection "receives the deliveries for the
rooms of the new identity". With `rooms`, the next full listing replaces
the joined rooms (design §5.7 step 4). Without it, nothing lists the new
identity's rooms, so the old identity's rooms cannot be told apart from
the new one's, and design §5.7's reason for removing them (the new
identity may not see them) has no path.

- Question (ours): drop every room on an identity change without `rooms`,
  and learn them again from messages, or keep them?
- Interim (M2.2c): they stay; the probe's partial listing merges. A room
  the new identity cannot see gets no new messages. The `…` comes back on
  tracked rooms when the account is not the same (`SameAccount` false).
- Test: none yet; the sidebar half is in `TestEllipsisFollowsTracked`.

### N82. A room title that starts with `#` (§4.2)

A room's `title` is a plain string; the UI shows a room as `#name`. A title
that already starts with `#` would show as `##name`, while the order ignores
one leading `#`.

- Interim (M2.2c): a title that starts with `#` is shown as written, with
  no second `#`, and sorts without it.
- Observe: whether apron-go/11 and the demo allow or strip a leading `#`.
- Test: `TestN82_TitleWithHashNotDoubled`.

### N83. Your reactions and messages under an earlier `user_id` of your account (§3.3.3, §4.7; N70)

After a `user_id` change of the same account (N70), "logged records keep
the old `user_id`. Clients MAY treat it as the new identity" (§3.3.3). The
pane marks your own reactions by comparing with your `user_id`, and M2.3
sends `reactions` that replace your set (§4.7).

- Question: is a set under the old `user_id` still yours: marked as yours,
  and replaced when you react again?
- Interim: compare with the newest `user_id` only (`RoomView.You`). After
  a rename, your earlier reactions are not marked as yours.
- A possible later change: keep the earlier `user_id`s of a same-account
  change for the session, and compare with all of them.
- Test: `TestN83_OwnReactionsByNewestUserID`.

### N84. What the pane shows between a change to another account and its listing (§3.3.3; design §5.7)

After the connection changes to another account (a new guest, or a `user`
notification without `old` naming you), the connection "acts as the new
identity" and clients "derive per-user state again" (§3.3.3). The store
keeps the previous identity's rooms until `room_list` answers for the new
one (design §5.7 step 4), and that may never come if the connection drops
first.

- Interim (M2.2d1): until the rooms are listed for the new identity, the
  watched room's view has no rows (Loading), also between connections.
  The same account under a new `user_id` (N70) keeps its rows. When no
  listing will come (`room_list` answered `unsupported` (N62), or `rooms`
  gone), the rooms held go, as a listing would drop them, and the rows
  show again. A server without `rooms` from the start is N81.
- The quotes of linked messages (M3.10m) wait the same way: the session
  tells none until the rooms are listed, or will not be; a server without
  `rooms` goes on telling them.
- Found by the spec review of M2.2d1.
- Tests: `TestN84_NoRowsUntilListed`, `TestN84_SameAccountKeepsRows`,
  `TestN84_UnsupportedListingShowsRows`, `TestN84_LeaveSentUntilListed`
  (M3.1d1: a leave waits for the new account's listing; when it is
  refused, the rows are no listing of this account, and the leave is
  sent unchecked), `TestN84_RefusedRelistingLearnsFromMessages`,
  `TestN84_RefusedRelistingTracksNoJoined` (after a refused re-listing
  the sidebar is unlisted and untracked and learns rooms from messages,
  and a `room_update` joined tracks nothing, as a first connection
  without a listing, N62), `TestN84_QuotesWaitForTheListing`,
  `TestN84_QuotesWithoutRooms` (the quotes).
### N85. The name of an untitled private room: `room_id` or its people (§4.2, §4.2.4)

The spec's field table (§4.2) says of `title`: "optional plain string;
absent falls back to `room_id`". The web client (apron-chat/apron-web,
`peopleTitle` in `src/lib/protocol/client-views.ts`) does otherwise for an
untitled top-level private room: it names it after its members other than
you, their names sorted and joined with ", ", or "You" when no one else is
left, and "Private room" while the members are not known. Its comment says
the `room_id` "is no name". The demo server makes such a room with only you
in it (`private_…`), which the web client shows as "You" and the spec's
rule as `private_1796…`.

- Question for the spec's authors (clarification needed; the user raises
  it): should the spec name untitled private rooms after their people, as
  the web client does, so every client shows the same name? And what is the
  demo's one-member private room for?
- Interim (the user's call, 2026-12-04): follow the web client, for
  top-level private rooms whose title shows nothing. Every other room
  still falls back to `room_id`. Details:
  - "Private room" until a complete member list came (`room_list` or
    `room_update` `joined`, §4.2.2); memberships alone are only the
    changes seen.
  - A truncated list (`member_count`, §4.2.1) ends in `+N`.
  - A member whose name shows nothing shows its `user_id`. A name that
    starts with `@`, `#`, or `~` (or a look-alike) also shows
    `(@user_id)`, as it could pass for an id or a room; so does a name
    shared with another user (N86).
  - Names: the kept current one first (the `users` of `room_list` and
    `room_update`, a `user` notification, the user object of a live
    membership that joins, and since M2.4f1 the `members[]` of
    `room_list` and of `room_update`'s `joined` rooms, merged (N136), and the
    `you` of the `auth` and `me` results, complete; design §4.3), else the
    member's recorded object (§3.3.1). A `users` object with `name` `""`
    clears it, one without a `name` field keeps none, so the title shows
    the user_id, no name being known (N168, N136): `room_update`'s
    `users` are taken as complete as the listing's (§4.2.3 does not
    say). Since M2.4f1 (brief `docs/briefs/M2.4f1.md`) every user's name
    is kept (design
    §4.3), and the name a live membership that joins gives is taken for
    every user, not only these rooms' members. A `name` of `null`
    (off-schema for a string) is a value, as §3.3.1 has it, and clears
    the kept name as `""` does, in a `user` notification and a joining
    membership too.
  - A membership, a changed name in `users`, a rename in a `user`
    notification, or memberships in a catch-up page send the room again,
    so the name follows.
- Not asked yet, for the same question: what a client shows for a
  truncated list, and for two rooms that get the same name (every room
  with unknown members is "Private room", every solo room "You"; the web
  client has the same property).
- `tail` still prints the `room_id` for such a room.
- Tests: `TestN85_PeopleOfUntitledPrivateRoom`,
  `TestN85_MembersFollowMemberships`, `TestN85_NamesFollowUsers`,
  `TestN85_KnownTruncatedCleared`, `TestN85_RejoinAndYourName`,
  `TestN85_UntitledPrivateRoomNamedByPeople`,
  `TestN85_JoinerNameForEveryUser`, `TestN85_NullNameClears`.

### N86. Which users count for `Name (@user_id)` (§3.3.1)

§3.3.1: clients "MUST do this when they know another `user_id` with the
same name". Rooms named after their people (N85) show other users' names
outside message rows.

- Question: does "know" include your own `user_id`, and users known only
  from another room?
- Interim: yes to both. A user counts by their `user_id` too, in each
  place below: each is compared by the collision key of their shown name
  and by that of their `user_id` (design §4.3), so a name that is another
  user's ID, or looks like it, is told apart. A user's own ID never counts
  against them. One shown by their ID alone does not get it added because
  another user's name or ID looks like it, with three exceptions: an ID that
  starts with `@` or `#` or looks like `apron-tui`, or one drawn as a name with
  its ID (below), is still followed by itself in the pane, the view overlay and
  the texts of `/invite` and `/remove`; those texts always add it for a person
  found by a name that is not exactly their ID; and in the name of a room named
  after its people it is added when another of the users compared is *shown* by
  the same key, as a name or as an ID in place of one (`alice (@alice)` and
  `aIice (@aIice)`), or when it starts as an ID or a room would. Among a
  server's rooms named after their people, a name (by the
  collision key, design §9.2) held by two `user_id`s, or by one of them and you,
  shows `Name (@user_id)`. Found by the reviews of N85.
- Your own name follows a `you` notification (`YouUpdated`).
- The quotes of linked messages (M3.10m, brief `docs/briefs/M3.10m.md`, B12): a
  quoted author of the pane's server counts among the pane's people once the
  quote has been laid out, which reaches about a page past the view, so that a
  header does not change back as the quote scrolls away; authors of another
  server are compared only among themselves. An author with no kept name counts
  by the recorded name of each of their messages quoted at the time, so by more
  than one after a rename; a later quote of theirs replaces these. The last 500
  are kept, in at most 256 KiB; one too large for that is passed over alone, and
  is still compared with those kept.
- A name that would read as the first row of a quote (it starts with `↗` or `↪`,
  or with `^` or `>` and a blank, or is only `^` or `>`) is followed by the ID,
  as one that starts with `~` is (M3.10m, B2). A header too wide for the pane
  loses the end of the name, then the time, before the ID. Not a spec rule:
  ours.
- A name that could pass for a name with its ID is followed by the ID too: one
  with an `@` that follows no letter or digit, or with the look-alike mark (`≈`
  or `~=`), as `alice (@alice)`, but not a name that is the user's own ID,
  unless that ID holds a character that shows as a space or as nothing (U+2800
  is valid in an ID; M4.4a3, B8 of `docs/briefs/M4.4a3.md`; the member list
  too). Not covered: other characters that only look like `@`, a parenthesis or
  `≈`. Not a spec rule: ours.
- In the first row of a link quote alone (M3.10m, B18), an author's name that
  holds the row's separator (` · `, in ASCII mode ` - `, the blanks around the
  name counted) is followed by the `user_id`, and a room's, a thread's or its
  room's title that holds it by the ID of the linked room; so is an author's
  name of more than 24 cells, which the row cuts. A name that is the ID already
  gets no second one. Not covered: other dots, such as `•`, and shorter names
  that a narrow row cuts (the user, 2026-12-27). Not a spec rule: ours.
- The message pane (M2.2d2): the authors of the room's view, the authors
  it quotes, and you count, so two authors with one name show
  `Name (@user_id)` in headers and quotes (found by the M2.2d2 spec
  review). Since M2.4f1 (brief `docs/briefs/M2.4f1.md`), authors and
  quoted authors are shown from the kept user object (§3.3.1), which the
  room view carries for the users its rows show, the recorded `from` as
  the fallback; a name cleared shows the `user_id`. The same set of users
  counts, with their kept names, and a rename draws earlier messages
  under the new name. Telling apart against every kept user of the
  server stays open, with the question.
- The view overlay (M2.4f2, brief `docs/briefs/M2.4f2.md`, B5): the
  message's reactors count with the pane's owners, for the reactors'
  names and for the header's author (and the reply quote's), so an
  author and a reactor of one name are told apart there (found by the
  M2.4f2 spec review). The pane's own headers don't count reactors. A
  reactor with no kept user object shows as its `user_id` (N138).
- Your outbox rows (pending, failed, sent) name and count you as the pane
  does: your kept name where the room's view has one, else the signed-in
  name, followed by `(@user_id)` when another author in the pane has it
  (fix `fix/outbox-twin-name-rows`; a row made as another user keeps its
  `user_id` name). A row of a post to a room no longer listed, drawn in
  the server's first room, is named by that pane's view and authors, as
  its other rows are (decided by the user, 2026-12-18).
- The texts of `/invite` and `/remove` (M3.2a5, brief
  `docs/briefs/M3.2a5.md`, B3) name the person as the pane names an
  author: the kept name, `Name (@user_id)` when another user of the people
  index has its collision key, as their name or their `user_id`, or the name
  starts with `~`, `@` or `#`, or as a quote does, or could pass for a name with
  its ID (both above), the ID as typed when
  the index holds no name.
- The people index (mentions, the typing part, `/invite` and `/remove`)
  counts the users it keeps beside its people too, those it knows only as a
  sender in a room with no member list and the members past its cap, by the
  name it keeps and by `user_id`, each user once (fix
  `fix/shared-names-count`). A sender with no kept name counts by the recorded
  one (fix `fix/sender-name-not-counted`): the `from.name` of their newest
  message by `message_id` (not by `log_id`: an edit may repeat the name of the
  time of posting, §4.4), over the rooms with no member list and the account's
  IDs; a newest message with no name gives none. A message that was moved
  gives the name of its current snapshot (the greater `log_id`), also while
  the room it left still has the earlier one's. A kept name, a cleared one
  too, comes first; a user kept with no name field (N168) gets the recorded
  one, you do not, nor does an ID that another account took over (N94). A
  person of the index keeps their name, an empty one too, and a member past
  the cap the member's name. The store keeps one name per sender and room,
  counted in its byte budget, and the index cuts it as a kept name. Accepted:
  when the kept users pass their limit (50,000, or 32 MiB; design §4.6), a
  user who is let go is one with no kept name, so a name they cleared counts
  again from their messages.
- One account's earlier and current `user_id` are one person, not two (the same
  fix). Question: §3.3.1's MUST speaks of "another `user_id` with the same
  name", and §5.3 of two known `user_id`s that share one; by the letter an
  account's two IDs are such a pair. Does §3.3.3's "Clients MAY treat it as the
  new identity" reach that rule? Interim: yes, which departs from the letter.
  The pane counts each under the newest one, by the links the room view carries
  (`RoomView.Newest`, N87), so someone who registered as a guest gets no ID
  added for themselves. The authors a pane remembers as quoted under a link
  count the same way, also once the quote has scrolled away
  (`Quotes.Newest`). The earlier ID stays taken, each line keeps the ID its
  message has where another account has the name, and IDs the client does not
  link are two people.
- The name never pushes out the ID after it: the name is cut, ending in `…`
  (the user, 2026-12-22). An author line, a reply quote, the view overlay and
  the name of a room named after its people: 64 cells for both, the ID up to 40
  of them, the name the rest (the whole room name keeps its 64 cells, its end
  cut). Padding does not hide it either: `sanitize.Ident` takes the blank U+2800
  as white space.
  The texts of `/invite` and `/remove`: the name 40 cells, then the ID in 20
  with its mark, for a person given by their exact ID as for one found by name
  (this replaces the cut of the whole to 40 cells of M3.2a5's B3).
- A desktop banner (slice M4.5a, brief B14 and B15) names its sender as the
  pane names an author: `Ada (@mallory) mentioned you` (the user, 2027-01-01,
  by the MUST). Who counts: the people index, and the authors that the
  message's own pane tells apart, by name and by `user_id`, each as a banner
  shows it, without `;`, `<` and `&`. 32 cells for both, the ID at least 20 of
  them. The members that an untitled private room is named after count the
  same way in the banner's title, where they are compared with the people index
  and the pane too, so the ID can stand there where the sidebar has none. Where
  the title is cut, a member that does not fit is left out whole, so that none
  but the first can lose its ID. Code: `bannerSender` and `bannerPeople` in
  `internal/ui/banner.go`; also `TestBannerSender`, `TestBannerSenderInPane`,
  `TestBannerPeopleRoom`, `TestBannerPeopleRoomASCII` and
  `TestBannerPeopleRoomThread`.
- Tests: `TestN86_BannerSharedNameKeepsID`,
  `TestN86_PeopleToldApartAcrossRooms`, `TestN86_YourNewName`,
  `TestN86_PaneAuthorsToldApart`, `TestN86_AuthorsFollowRenames`,
  `TestN86_KeptNamesToldApart`, `TestN86_YouCountUnderKeptName`,
  `TestN86_ViewReactorsToldApart`, `TestN86_OutboxRowsUnderKeptName`,
  `TestOutboxRowsToldApartFromTwin`, `TestN86_GoneRoomRowNamedByItsPane`,
  `TestN86_InviteNamesToldApart`. A quoted author whose ID changes later:
  `TestN87_QuotedAuthorChangesIDLater`, `TestN87_QuotedYouChangeIDLater`,
  `TestN94_QuotedAuthorsIDTakenLater`. A name that is another's ID:
  `TestN86_AuthorNamedAsAnotherID`, `TestN86_AuthorNamedAsYourID`,
  `TestN86_ViewNameIsAnotherID`, `TestN86_ViewOwnIDName`,
  `TestN86_MentionNameIsAnotherID`,
  `TestN86_MentionRedrawnWhenIDOwnerAppears`,
  `TestN86_InviteNameIsAnotherID`, `TestN86_PeopleNamedAsAnotherID`,
  `TestN86_TypistNamedAsAnAuthorsID`, `TestN86_AuthorNamedAsAQuotedID`,
  `TestN86_OwnIDNotRepeatedInRoomName`, `TestN86_LookAlikeIDsInRoomNames`.
  The ID after a long name: `TestN86_LongNameKeepsID`,
  `TestN86_NameAndIDShareCells`, `TestN86_LongNameKeepsIDInRoomName`,
  `TestN86_InviteLongNameKeepsID`, `TestN86_SwitcherFindsLongNameWithID`,
  `TestN86_PaddedNameKeepsID`, `TestN86_PaddedNameInRoomName`,
  `TestN86_InvitePaddedNameKeepsID`.
  Senders: `TestPeopleIndexSenderHasTheName`, `TestN86_MentionNameIsASenders`,
  `TestN86_InviteNameIsASenders`. Recorded names of senders:
  `TestN86_SenderNamedOnlyInMessages`, `TestN86_SenderRenamedInMessages`,
  `TestN86_NewestRecordedName`, `TestN86_KeptNameBeforeRecorded`,
  `TestN86_MemberNameBeforeRecorded`, `TestN86_RecordedNameInTheIndex`,
  `TestN86_RecordedNameCut`, `TestN86_RecordedNameRebuilds`,
  `TestN86_RecordedNameRebuildsAcrossRooms`,
  `TestN86_PersonsRecordedNameRebuildsNothing`,
  `TestN86_MovedMessageNewName`, `TestN86_CutThreadSenderKnownFromTheParent`,
  `TestN86_EmbeddedReplyNames`, `TestN86_StoreSenderName`,
  `TestN86_StoreSenderNameNotAString`,
  `TestN86_StoreSenderNameOlderSnapshot`,
  `TestN86_SenderNameBytes`, `TestN86_LongSenderNamesTrim`,
  `TestN86_SenderMessageNameToldApart`,
  `TestN86_PopupFindsSenderByRecordedName`, `TestN86_RecordedNameHostile`.
  One account under two IDs:
  `TestN86_EarlierIDIsOnePerson`, `TestN86_ViewEarlierIDIsOnePerson`.
  Quoted messages: `TestN86_QuotedAuthorsToldApart`,
  `TestN86_QuotedAuthorUnderTwoNames`, `TestN86_QuotedAuthorPastTheBound`,
  `TestN86_QuoteHeadParts`, `TestN86_NameWithAQuoteMark`,
  `TestN86_NameThatHoldsAnID`,
  `TestN86_NarrowHeaderKeepsID`.

### N87. Another user's new `user_id` or removed account, and member lists (§3.3.3, §4.2.2)

Logged records keep the old `user_id`, and "Clients MAY treat it as the new
identity" (§3.3.3); a removed account (`new: {}`) has its memberships
dropped (v10). The spec does not say whether the server also sends
membership records, or whether a client rewrites its member lists.

- Interim: a rename, or a new `user_id` with `old`, of a member of a room named
  after its people (N85) gives the member its new name, kept under both ids; the
  member list stays as the server last gave it, under the old `user_id`, until
  the next listing. A removed account leaves it at once (N74). Since M2.4f1
  (brief `docs/briefs/M2.4f1.md`) the name is kept under both ids for every
  user, yours too (`you` or `new` with `old`, N70): the old id stands for the
  new one from then on (design §4.3), so each later rename reaches it, and a
  `new` (or `you`) that leaves the name out takes the old id's kept one when the
  new id has no kept name, or stood for another account's newer id (N94). When
  neither id has a kept name yet, the link is still kept, and the new id's first
  name reaches the old one; at 50,000 such ids, or when the kept users pass 32
  MiB (design §4.6), the earlier ones are let go. An id stands for one account
  only, the latest that named it `old`, and an account keeps at most 64 earlier
  ids linked: past that, an old id keeps the name it has, so a hostile server
  cannot make each notification slower (§5.6).
  A removed account's kept user object is forgotten, under every id it
  had. The people index (design §4.3; slice M3.2a5) lists each member
  under the newest `user_id` of their account, by the same link, before
  the people are de-duplicated: a list that still holds a guest's old id
  gives the person under the new one (one person where it holds both),
  and your own old id is listed under your new one, so `/remove` of
  yourself by name is caught. One lookup per member; the member list
  itself is unchanged. The room view carries the same links to the pane for
  the users its rows show, authors, quoted authors and reactors
  (`RoomView.Newest`; fix `fix/shared-names-count`): the pane tells names
  apart by account (N86), and a link that arrives redraws what is drawn.
  An account that reacted under both IDs is listed twice by its name, as the
  count of two says. The authors a pane remembers as quoted under a link
  take the same lookup (fix `fix/quoted-id-change`): the pane in view names
  their IDs to the session (`NameQuoteAuthors`), which tells the newest one of
  each (`Quotes.Newest`) at once and after each change, whether the quote is
  laid out or not, in both directions: a link, a newer one, and none any more
  (N94). The remembered name stays the one last quoted. The author quoted by a
  draft's or an outbox row's copy of a message no longer loaded counts under the
  ID the copy has, unless a row still shows that ID. The link ends when the
  server names the old id as an account that exists (N94): when Y became Z and
  then X becomes Y, X and Y are one account and Z another; an account that takes
  back an earlier id of its own stays one.
- Tests: `TestN85_NamesFollowUsers`, `TestN87_NewUserIDAndRemovedAccount`,
  `TestN87_RenameAfterNewUserID`, `TestN87_NewUserIDWithoutName`,
  `TestN87_YourNewUserID`, `TestN87_NewUserIDLinkedBeforeNamed`,
  `TestN87_PeopleIndexUnderNewestUserID`; the room view's links:
  `TestN87_RoomViewNewest`, `TestN87_NewestOfQuotes`,
  `TestN87_MentionBesideAnEarlierID`, `TestN87_LinkRedrawsThePane`,
  `TestN87_QuotedEarlierID`, `TestN87_ViewReactedUnderBothIDs`,
  `TestN87_ReactorLinkRedrawsAMention`; the author of a linked message's
  quote (M3.10m): `TestN87_QuotedAuthorNewestID`; an author remembered from
  a quote that has gone: `TestN87_QuotedAuthorChangesIDLater`,
  `TestN87_QuotedYouChangeIDLater`,
  `TestN87_QuoteAuthorsToldAtOnceAndAfterChanges`,
  `TestN87_QuoteAuthorsNewestByFrame`, `TestN87_QuoteAuthorsOverASignIn`,
  `TestN87_QuoteAuthorsNotTold`, `TestN87_QuoteAuthorsChangeAndReverse`,
  `TestN87_QuoteAuthorsNamedAnew`, `TestN87_QuoteAuthorsWork`,
  `TestN87_QuoteAuthorsIdle`, `TestN87_QuoteAuthorsReplacedInRelay`,
  `TestN87_QuotedAuthorNothingToTellApart`, `TestN87_QuotedAuthorNotLinked`,
  `TestN87_QuotedAuthorsForgotten`, `TestN87_QuotedAuthorOfAnotherServer`,
  `TestN87_QuotedAuthorInTwoPanes`, `TestN87_QuotedAuthorOrders`,
  `TestN87_QuotedAuthorNothingChanged`, `TestN87_QuotedAuthorNewerIDBytes`,
  `TestN87_QuotedAuthorHostileNewerID`; the bounds:
  `TestN87_PeopleIndexLinksBounded`, `TestKeptUsersOldIDsBounded`,
  `TestKeptUsersUnnamedLinksBounded`.
- The member list (slice M4.4a4) gives an account under two ids as one entry,
  under the newest: its members as `store.Accounts` has them, and in every
  other room those who wrote, where the newest membership held of the newest
  id, else of the latest earlier id to have one, says whether the person left.
  Test: `TestN87_MemberListOneEntry`.
- The answer held for a room not joined (slice M4.4a5) has each account once,
  under its newest id. A later new `user_id` changes the id of the entry that
  has the old one, as the notification comes, and the rest of the entry
  stays; two entries that become one leave the new id's. Test:
  `TestN87_MemberAnswerIDs`.
- A banner's sender (slice M4.5a) is the newest ID with its kept name, for a
  message and an edit recorded under an earlier one (`liveApply`). Test:
  `TestN87_NotifySenderNewestID`.

### N88. Is a `~` `user_id` a system identity a client may trust for styling? (A.1, A.3)

A.1 (informative) names `~server`, `~room`, and `~private` as system
identities; A.3 says servers SHOULD NOT assign a `user_id` that starts
with `~` to a user. A logged message can come from a system identity too.

- Question: may a client treat every `from.user_id` that starts with `~`
  as the server's, and is that only a SHOULD for servers?
- Interim: yes. Any message whose `from.user_id` starts with `~`, logged
  or transient, gets the notice header by its ID and the notice style; its
  free-text name is never shown, also in a reply quote. A user named like
  one (`~server`, or `Server`) is shown with `(@user_id)` or by name in a
  user's style (design §8.5). Found by the M2.2d2 code and spec reviews.
- Test: `TestN88_SystemIdentityHeaderByID`.

### N89. A transient notice for a room not listed, or with no room before any is listed (§3.5.3, A.1, B.1; N17, N22)

A.1: a client shows a notice "even when it has no room to show it in
yet"; B.1's welcome comes on every connection, before `auth`.

- Interim (M2.4e2, brief `docs/briefs/M2.4e2.md`; design §4.6, §8.13):
  - A notice without `room_id`, with one that is not a valid id, or with
    one that is not a room of the sidebar is room-less: one entry of the
    server's log, `<sender>: <text>` (the sender ID through
    `sanitize.Ident`, the text through `sanitize.Line`, or the embeds'
    labels in brackets), in the notice color. It is never put in a room,
    no pane is made for it, and nothing is held: with no room yet it is
    logged at once. A notice that names a room of the sidebar shows in
    its room and is not logged.
  - It shows in the status bar for a minute, the current server's
    latest only; opening the server's panel clears it.
  - A room-less notice before the connection signed in is a welcome: it
    removes the welcomes of the server's earlier connections from the
    log, whatever their text, and goes to the status bar only on the
    server's first connection in the run, so a guest's new identity on
    each reconnect (design D1) and a new session after a sign-out are
    logged only.
  - Until M2.4e2 (from the M2.2d2 code and spec reviews and the re-check
    of their fixes): it went to the current room on its server, else the
    server's first room, held (up to 16) until there was one, and
    replaced a held or placed one of the same sender and text.
- Code: `internal/ui/notices.go` (`roomlessNotice`), the log's
  `dropWelcomes` in `internal/ui/serverlog.go`, the status bar in
  `internal/ui/statusbar.go`.
- Tests: `TestN89_RoomlessNoticeLogged`, `TestN89_WelcomeReplacedInLog`,
  `TestN89_WelcomeBarFirstConnection`, `TestN17_NoticePlacement`.

### N90. What may be removed from a reaction key before display (§4.7, §3.5.2)

§4.7 counts a key with joiners or variation selectors (a flag, a family,
a keycap) as one entry. `sanitize.Ident` removes them, which breaks the
emoji into others.

- Interim: a key is drawn through `sanitize.Line`: controls, escapes, and
  bidi controls go; joiners and variation selectors stay. Without Unicode
  mode 2027 the view draws a same-width stand-in for the cluster (design
  §9.1). Found by the M2.2d2 spec review.
- Test: `TestN90_ReactionKeyKeepsJoiners`.

### N91. When a thread is opened, and which H its first recovery takes (§4.3.5, §4.2.3)

§4.3.5: "a thread loads when the user opens it". Step 1 buffers "when
live delivery starts", but a thread may be opened hours later, and its
`latest_log_id` in room record frames is stale by rule: messages in a
thread do not cause `updated` (§4.2.3).

- Questions: what counts as opening, and for how long? Must a client
  buffer a thread it has not opened, or may it apply its live records and
  take another H when it opens it?
- Interim:
  - The UI opens a joined thread when the pane watches it. It stays
    opened, tracked and recovered after a reconnect, until it is left or
    reset by a listing, or the account changes. The watched room always
    counts as opened. A thread that is not joined is never tracked (V-P-8).
    The sidebar cursor (M2.2d4) passing a thread does not open it: only
    switching to it does.
  - A thread not opened applies its live records directly. When it is
    opened, H is the greater of the frame's `latest_log_id` and the
    newest record that came live, then step 3's newest page with
    `before: H`. From the frame's H alone, C stayed behind what was
    shown, and the next live record covered records that eviction had
    dropped from the direct thread (found by the code and spec reviews).
- Tests: `TestN91_OpenThreadHeadIncludesLiveRecords`,
  `TestN91_OpenThreadAfterTrim`, `TestN91_OpenedThreadSentTracked`,
  `TestN91_OpenedUntilLeftOrAccountChange`,
  `TestN91_CursorPassingThreadDoesNotOpenIt`.

### N92. What bounds a room while its pane is scrolled back (Design §4.6)

Scrolled back in selection mode, the pane tells the store the oldest
message its view and a page above it need (M2.2d3). The store keeps that
and everything newer, and skips the room's count limit, so that what is
read is not trimmed. Live messages keep coming, though: a pane left
scrolled back in a busy room (a phone in a pocket) would grow the room past
50 000 messages and the byte budget, without bound (found by the M2.2d3
spec review).

- Interim: past `RoomMessagesMax` (50 000) messages, or still over the
  byte budget after every other eviction step, the room in view is
  trimmed as at the bottom: to its newest 4 000, or its newest
  `EvictKeep`. What was being read may go; the pane moves to the oldest
  message kept, and loading older stops (`ViewLimited`). Slice e's
  memory-limit row says why on a server without `history`, and the older
  row stands at the top on one with it (`TestN92_TrimmedDirectRoomSaysNotKept`).
- Target (M2.4, with gap rows): on a server with `history`, the pane stays
  where it is: the store keeps the view, a page around it, and the newest
  page, and drops the middle as a gap that loads again when scrolled down
  to (D§6.4 `LoadGap`). That needs a trim in the middle of a room that
  keeps I1 and C. Without `history` the middle cannot come back, so the
  interim rule stays.
- Target built (slice M2.4c, `docs/briefs/M2.4c.md`): in a covered room
  on a server with `history`, past `RoomMessagesMax` or at the byte
  budget's last step, the store keeps the messages from the view's `keep`
  up to `hi`, the last message within two pane heights below the view
  (past the load ahead's one pane height), and the newest 4 000 (or
  `EvictKeep`), and drops the middle as an ordinary gap row; C does not
  move. Loading older stays allowed after a middle trim at the count
  limit; at the byte budget, its step 3 (the room in view trimmed to
  what the viewport needs) may already have stopped it, and the older
  row then reads `memory limit reached`. It waits while a recovery or page
  load of the room runs, and keeps the four-segment cap by trimming the
  segments older than `keep` first. The interim rule stays for direct and
  failed rooms, a server without `history`, a pane that gives no `hi`
  (or one below `keep`), a cut that would still leave more than four
  segments, and two parts with nothing between them (N130).
- Tests: `TestN92_ScrolledBackCountBound`, `TestN92_ScrolledBackByteBound`,
  `TestN92_MiddleTrimCount`, `TestN92_MiddleTrimBytes`,
  `TestN92_MiddleTrimKeepsViewPart`, `TestN92_MiddleTrimKeepsI1`,
  `TestN92_MiddleTrimSegmentCap`, `TestN92_MiddleTrimWaitsForLoad`,
  `TestN92_FailedRoomKeepsInterim`, `TestN92_MiddleTrimThroughSession`,
  `TestN92_MiddleTrimWaitsForPageLoad`, `TestN92_PaneStaysAfterMiddleTrim`.

### N93. Where a server error without a request is shown (§1.1; N43, N89)

§1.1: an error that replies to no request has no `id`, and the server
may close the connection after it. The client reports each one but
`denied` (`client.Notice`), and `tail` prints it; the UI dropped it
(found from outside feedback, 2026-12-04). A server that is full sends
`retry_after` this way, maybe before the `server` frame (N43), and then
closes: the close's reason is the close code and the close frame's own
text, so the error's message shows only if the UI shows it. N89's rules
for the server's notices do not fit: an error has no sender.

- Interim (M2.4e2, brief `docs/briefs/M2.4e2.md`; design §4.6):
  - Each error is an entry of the server's log, `server error:
    <message>`, the message through `sanitize.Line`, in the warning
    color (design §9.2: the prefix is ours). It is logged when it comes,
    so it sits above the lines of a close that follows it.
  - The latest is the server's reason where N79 shows one: in the status
    bar for the current server, else on its sidebar row. N79's problem
    comes first, then the state's reason (M2.4d). It goes when the next
    connection starts: it belongs to the connection it came on (the
    M2.2e code review).
  - It is never put in a room, and never takes the status bar's notice
    slot (N89).
  - An id-less `denied` is not a notice: it ends the session, and its
    message is the signed-out reason (design §5.5), logged as
    `signed out:`.
  - Until M2.4e2 (M2.2e): a local notice in the current room on its
    server, else the server's first room, kept as the reason while the
    server had no room.
- Code: `internal/ui/serverlog.go` (`logError`), `internal/ui/events.go`
  (`client.Notice`'s case), `internal/ui/states.go` (`rowsState`), the
  status bar in `internal/ui/statusbar.go` and the
  sidebar in `internal/ui/sidebar.go`.
- Tests: `TestN93_ServerErrorsReported` (client: each error but `denied`
  is a `Notice`, also before the server frame and when a close follows),
  `TestN93_ServerErrorLogged` (UI: the entry, its color, above a close's
  lines), `TestN93_ErrorNotInNoticeSlot`, `TestN93_ServerErrorShown`
  (the reason, sanitized, in no room, N79 first),
  `TestN93_KeptErrorGoesWithItsConnection`;
  `TestN93_StateReasonBeforeServerError` (M2.4d: the reason of a
  waiting, signed out or disconnected server before the error);
  `TestN93_SignedOutBeforeServerError` (M2.4e2: on the sidebar row too,
  a sign-out after an error of the same connection);
  `FuzzShellView`.

### N94. A removed account's user_id given to a new account (§3.3.1, §3.3.3; N74)

§3.3.1 calls a `user_id` stable, which does not say it is never used
again. After a removal (N74) the client ignores records of that user_id
that arrive later, so a page sent before the removal brings nothing back.
If the server gives the user_id to a new account (a guest id, a name
registered again), ignoring it for good would drop every message of the
new account without a trace (found in the M2.2e spec review).

- Question: may a server give a removed account's `user_id` to a new
  account? If not, the spec could say so in §3.3.1.
- Interim: a removal is remembered for the connection only: frames sent
  before it are the ones that can carry its records, and a new
  connection's are not. A user notification that names the user_id as an
  account that exists (`new` or `you`) ends it too.
- A `user_id` that an account changed from (`old`, N87) can be given to
  another account too. Interim (fix `fix/shared-names-count`): it stands for
  the newer one until the server names it as an account that exists: a later
  user notification (`new` or `you`), a sign-in's result (`you`: the links
  outlive a connection), or a live membership that joins. Then the two are
  told apart, and the first account's earlier messages under it are shown as
  the new account's. A notification that also has an `old` links that id to
  this one, so an account that takes back an earlier id of its own stays one,
  and keeps its name when the notification leaves the name out (§3.3.3: only
  what changed is sent). When another account takes the id so, the id takes
  the kept name of `old`, a cleared or absent one too. If `old` is not kept,
  both ids are kept with no name (absent, N168) until one comes: the first
  account's name stays on neither.
- The people index does not take the name that messages, or an earlier
  membership, record under an ID that another account took over (N86; fix
  `fix/sender-name-not-counted`): they may be the first account's, so while
  the ID has no kept name it counts by the ID alone, until a user object names
  it (decided by the user, 2026-12-27). So a name that only the new account's
  own messages give does not count. It holds for each way above of naming the
  ID, with a name or without, the ID kept or not, and also when a later
  complete object has no name. It holds too when the change of account shows
  only later, as a notification names the ID as the `old` of an account other
  than the one it stands for: the messages under it do not name that account's
  new ID, and its own messages do. It does not hold for an account that a
  notification shows taking back an earlier ID of its own (`old` is of the
  account the ID stood for). A name kept from before the change still counts
  until a user object replaces it, as in the pane (decided by the user,
  2026-12-27). A mark stays when the kept users are trimmed and when the
  account is removed, so it holds for the next one to have the ID too.
  Accepted: the client marks at most 4,096 such IDs, 1 MiB of them, and the
  oldest marks go first (design §4.6). It knows of no change of account for an
  ID whose link went before (N87: a trim of the kept users, or a link that
  waited for a name). And an account that takes back an ID of its own is taken
  for another one when its live join arrives before its user notification (the
  join ends the link that would tell), or when no notification tells of it: it
  then counts by the ID alone until a user object names it.
- A membership ends the link only when its `log_id` is past the one kept for
  that user in that room, and past the complete member list: the same record
  delivered again, or late, leaves it. Only a record with one entry in
  `members` counts, as live ones have (§4.2.2): before a server discards
  history it appends one that lists every current member as joined (§4.3.3),
  perhaps still under the old id. Accepted: real joins of several users sent
  in one live record leave the link until the id is named another way. A
  listing, or a `users` object, that names it does not end the link: a server
  may leave the old id in its member lists (N87).
  Accepted gap (the user, 2026-12-23; design §9.10): a new account that only
  posts under the id, with none of these seen, stays linked. A message under
  the old id can also be the first account's own, delivered just after the
  change; it needs a server that reuses ids, and aprond never does.
  Code: `keptUsers.existsAs`, `keptUsers.otherHas`, `keptUsers.reused`,
  `keptUsers.renamed`, `takenIDs`, `loop.recordedName`, `loop.indexName`,
  `endReused`, `Store.MembershipNewer`. Tests: `TestN94_EarlierUserIDReused`,
  `TestN94_ReusedUserIDKeepsItsName`, `TestN94_ReusedIDTakesTheNameOfOld`,
  `TestN94_ReusedIDTakesNoRecordedName`,
  `TestN94_TakenOverIDTakesNoRecordedName`,
  `TestN94_SignedInIDTakesNoRecordedName`,
  `TestN94_TakenOverIDTakesNoMembershipName`,
  `TestN94_TakenOverMarkStays`, `TestN94_NextHolderTakesNoRecordedName`,
  `TestN94_TakeoverSeenAtTheNextIDChange`, `TestN94_TakenOverMarksBound`,
  `TestN94_NewestAfterAReusedOrTakenBackID`,
  `TestN94_ReusedIDTakesItsOwnLinks`, `TestN94_YouTakeAReusedID`,
  `TestN94_SignedInUnderAReusedID`, `TestN94_JoinerNewerThanHeld`,
  `TestN94_MembershipNewer`, `TestN94_QuotedAuthorsIDTakenLater`; the gap:
  the last step of `TestN87_RoomViewNewest`.
- Code: `internal/store/forget.go` (`NewConnection`, `Unremove`),
  `internal/client` (`applyServer`, `userNotice`).
- Tests: `TestN94_RemovedUserIDReused`.
- M3.9b1 (2026-12-22): a `typing` from a removed user is ignored until the
  server names them again, and the removal ends one kept. Code:
  `takeTyping`, `keptTypists` (`internal/client/typing.go`),
  `Store.Removed`. Tests: `TestTypingIgnored`, `TestTypingForgotten`.
- M2.3e (2026-12-09): when the session ends because the server removed
  the account (§3.3.3: clients forget the user's records), the UI drops
  that account's input history on the server, so a new account given
  the user_id later sees none of it (Design §8.3). Test:
  `TestN94_RemovedAccountHistoryDropped`.

### N95. What a retry shows when the history cannot be retried now (design §6.5, §8.6; N65)

A retry on a failure row (`Enter` on it, or its menu's `Try again`; the key `R`
went in slice M4.1e3, `docs/briefs/M4.1e3.md`) asks the client to recover the
room again (`Session.Retry`). Between connections, before the listing, or while
the server's `retry_after` wait runs (N65), it does nothing: a reconnect, or
the end of the wait, recovers the room by itself. The row said "retrying the
history…" and the retry waited for a result that did not come (found in the
M2.2e reviews).

- Question (ours): what should the row say then?
- Interim: "retrying the history…" only when the server is live; any
  change of the connection clears it, and a retry never waits on it. A retry
  that fails again is reported (`RoomRecovery`), though a repeat failure
  on its own is not. Saying "waiting for the server" with the time left
  waits for the status bar's reconnect states (M2.4). "retrying" shows
  only when the ask was queued: when the command queue is full, `Retry`
  answers false, the row keeps offering it, and the status bar says
  "not retried: too busy; press Enter again". After the session ended
  (`Closed`), a retry asks nothing: the row keeps offering it and the
  status bar says `<server> is not signed in: nothing sent`, in the warning
  style (fix-session-state-gate, F2; design §8.5). A signed-out server's
  rows are out of view until it signs in again.
- Tests: `TestN95_RetryNotStuck` (pane), `TestN95_RetryFailingAgainIsReported`
  (client), `TestRetryQueueFullLeavesRowRetryable` (pane),
  `TestRetryFailureRowAfterSessionEnds` (pane),
  `TestN95_RetryAfterSessionEnds` (pane).

### N96. Where the read cursor starts without a saved or server cursor (design §4.5; §4.6)

Without a read cursor from the server (`activity`, §4.6; taken since slice
M3.8a1, design §4.5), apron-tui keeps `R` itself, in memory; the cursor the
last run saved starts a tracked room's (below).
Design §4.5 says what moves a missing `R` (the first attended view of the
newest message), not what counts as unread before that. Counting the whole
history would mark every room unread at each start; counting nothing would
hide what arrives while the program starts.

- Question (ours): what counts as unread in a room with no `R`?
- Interim, as the web client does with no saved cursor (apron-web,
  `read-positions.ts`, `unread.svelte.ts`; agreed on the M2.2f mockup,
  decision 5A): what a tracked room holds after its first recovery of the
  process, completed or failed, counts as read, and `R` starts at its
  newest message, or at its head when that is greater (a failed recovery
  holds little: the retry's page must not count). A later recovery (a
  reconnect) does not move it, so what it brings is unread. A direct room
  (no history, or a thread not opened) starts at its *watermark*, as
  the web client's (`unread.svelte.ts`): the newest position known when
  the session first sees the room, the greater of its `latest_log_id`
  and the newest message held then (0 with neither). A room in the
  account's first listing is first seen at that listing; one named later
  (a thread in a `room_update`'s `updated`, or a later listing), when it
  is named. The watermark is fixed when taken: records applied later do
  not raise it, so it is never read from the room's head, which grows. A
  message at or below it is read, whether it comes as an edit, a move
  into the room (§4.4) or anything else, live or with a recovery; a
  message created after it counts, and so does its edit while unread
  (once), and so does a message moved in from another room with a
  `message_id` above it. When the room becomes tracked (a thread
  opened), its first recovery's page counts as read up to the oldest
  message that came live unread; a live message that came during that
  recovery is applied with its page, and counts as read like it. `R` is set from the room's phase
  (Live or Failed) at the end of each turn, not from an event, since a
  failure is reported only once. Leaving a room, or its restart on another
  log (N3), forgets its `R` and its watermark (taken again when the room
  is next first seen). A change to another account forgets the tracked
  rooms' `R` and the watermarks, and starts the direct rooms' held again
  at 0, counted for the new user_id: what a direct room holds counts as
  unread for the new account, while a tracked room's counts as read, on
  purpose (a direct room has no recovery to settle at); a room first seen
  after the change gets its watermark from the new listing. A change of user_id on the same account (N70) counts
  again for the new one only: your messages under the old one count as
  unread after `R`. A message moved in (§4.4) with an id at or below `R`
  is not unread. The session saves `R` (state.json's `read`; D-M1 of the
  M2 design review, 2026-12-16: before, the UI saved it). Changed by the
  user on 2026-12-12 (fix-closed-app-unread): the saved cursor starts the
  count as well as placing the divider. A tracked room's `R` starts at the
  lower of the `R` above and the saved one (`Config.Saved`, the session's
  saved state for the signed-in user_id), raised to your newest message
  after it at or below the `R` above (N128). Messages that came while
  apron-tui was closed count as unread, as a lower bound when the room does
  not hold all of them; settling rings nothing (a first recovery rings
  nothing; nor does the retry of a failed first recovery). The start is never
  below what a Read, a mark or the server's read cursor (slice M3.8a1) moved
  the room's `R` to in this process (an instance that saves nothing keeps the
  file's cursor for the whole run). A room whose log restarted (N3) in this
  process never takes a saved cursor again, an account change included; an
  account change takes the new user_id's for the other rooms.
  The earlier interim, "counting waits for M3's read cursor sync", is
  dropped. Since slice M3.8a1 the server's cursor starts the count too, the
  later of the two (design §4.5). A room that no
  record has named when its first
  change is counted (a thread whose moved snapshots come in its parent's
  history, §4.3.1 and §4.4, with no listing or `updated` before; N127)
  takes its watermark then: the newest message held, as the web client
  "first sees it" (decided by the user, 2026-12-11). That mark is
  provisional: the record, when it comes, takes it again from
  `latest_log_id`, and moves a direct room's `R` up to it. A server
  without `rooms` (§3.4) names no room by a record: a room there starts
  at 0 (decided 2026-12-12). Known risk: a
  brand-new message that reaches a thread before any record names it
  reads as read; and a user who is not a member of the thread gets its
  messages only as moved records through the parent. To be revisited
  after feedback.
- Found by the spec review, not fixed: on a server with `history` and
  without `rooms`, the N6 probe page counts as unread in direct rooms. No
  such server is known (N6).
- Seen in the hand check (2026-12-04): a room joined while apron-tui runs
  counted its first messages as read or unread depending on whether they
  came before or after its first recovery ended (a race). Decided by the
  user (2026-12-04): such a room counts everything it holds as unread. A
  top-level room joined while running starts at `R` 0 when its first
  recovery ends, or at what was read of it while direct: one named by a
  `room_update`'s `joined`, or by a later listing, when the account's
  listings and joins since its first listing have not named it (left
  rooms are forgotten). Whether a room has a track does not count: a
  server without history tracks none. A room named again (a listed room
  repeated in `joined`, §4.2.3) is not a join: the listing wins. The
  first listing of a new account is its start, as at launch. A join stays
  one through a failed first recovery and a restart on another log (N3),
  until it is read.
  A thread is read as before: it recovers when you open it.
- Slice M3.10h (B1): a room or thread read without joining has no `R`
  while it is not joined. When it is joined, `R` starts at the position
  the read had reached at the join, or at the server's cursor when that is
  later: only what came after counts, no older page is loaded to count,
  and it rings once. With nothing loaded, or another log at the join, a
  room counts everything, as any room joined while running. A thread with
  something loaded starts at its position and rings nothing; with nothing
  loaded it counts nothing. On a server without `rooms`, or that refused
  the room list, no room is joined: a room read before counts there as any
  other, with `R` at the position rather than 0. Joined by the next room
  list, its `R` does not go back below what was read meanwhile; not joined
  by it, that `R` is forgotten, and a later join starts at the position.
- M2.4a1, step 7 (Design §6.4, B4): its target is `R + 1` for a room whose
  `R` is known, `1` for a room joined while running (all it holds counts),
  else `C0 + 1` of a saved checkpoint; with none of these (a room's first
  recovery) nothing is filled, since what it holds is read. Step 7 never
  pages into a gap: with a segment below the tip (a capped recovery left a
  gap), it does not run, and the count stays a lower bound until the user
  loads the gap (the user, 2026-12-10; `TestFillStopsAtGap`).
- The session saves `R` in state.json (`read`; the UI did until D-M1,
  2026-12-16), and the next
  start places a room's divider after it: the room opens with `new
  messages` where the last run read to. Since fix-closed-app-unread the
  session counts from it too (above), so the room shows its mark. Once
  its newest message is drawn in view, the saved `R` moves there.
- Evidence for the revisit: the read-state log (`reads.log`,
  docs/CONFIGURATION.md "Files") records each `R` set and why, what a
  direct room counts, each divider placed and each cursor saved, across
  runs.
- Fixed (fix-thread-edit-unread; seen 2026-12-10 and 2026-12-11): a later
  snapshot of a message from before the start (an edit, a move, a server
  update) counted as unread in a direct room at `R` 0, since unread is
  by `message_id`; opening the thread then put `R` below it, and the
  divider above its first message. The watermark above fixes it, for
  three routes: a live edit, the moved snapshots that the parent's first
  recovery brings (`direct-start`), and a thread made while running.
- Code: `internal/client/unread.go` (`markRoom`, `settle`, `joinedRead`, `listed`,
  `leftRead`, `restartRead`, `resetReads`, `syncUnread`),
  `internal/client/track.go` (`trackListed`), `internal/client/live.go`
  (`liveRoomUpdate`), `internal/client/saved.go` (`loadSaved`,
  `savedRead`, `savedStart`'s cursor), `internal/ui/state.go` (the
  divider); the log: `internal/client/readlog.go`.
- Tests: `TestN96_ReadStartsAfterFirstRecovery`,
  `TestN96_DirectRoomCountsFromZero`, `TestN96_ThreadOpenedKeepsLiveUnread`,
  `TestN96_FailedThenRetryCountsAsRead`,
  `TestN96_AppliedWithRecoveryCountsAsRead`,
  `TestN96_RoomJoinedWhileRunningCountsAll`,
  `TestN96_RoomJoinedWhileDisconnectedCountsAll`,
  `TestN96_NewAccountListingIsAStart`, `TestN96_HistoryGainedIsNotAJoin`,
  `TestN96_JoinedAgainIsNotAJoin`, `TestN96_JoinedRoomRestartedStaysJoined`,
  `TestN96_LeftUntrackedRoomForgetsR`,
  `TestN96_JoinedRoomReadThenRestartedIsRead`,
  `TestN96_SavedReadPlacesDividerAndMark` (ui),
  `TestN96_SavedReadStartsCount`, `TestN96_SavedStartRaisedToOwnMessage`,
  `TestN96_SavedReadThreadOpened`, `TestN96_SavedReadWasDirect`,
  `TestN96_SavedReadFailedRecovery`,
  `TestN96_SavedReadFailedThenRetryRingsNothing`,
  `TestN96_SavedReadNeverBelowThisProcessReads`,
  `TestN96_SavedReadNotForJoinOrReconnect`,
  `TestN96_SavedReadRestartAndAccountChange`,
  `TestN96_UISessionGetsSavedReads` (cmd), `TestReadLogSavedCursor`,
  `TestSavedReadsOfAnotherUserIDNotTaken`, `TestSessionSavesReads`,
  `TestSessionSavesReadAtEnd`,
  `TestFillForUnread`
  (`joined`, `none`: the step 7 target), `TestFillStopsAtGap`,
  `TestN96_DirectRoomEditOfOlderMessageIsRead`,
  `TestN96_DirectStartMovedOlderMessageIsRead`,
  `TestN96_ThreadMadeWhileRunningMovedInIsRead`,
  `TestN96_WatermarkIsFixedWhenTaken`,
  `TestN96_WatermarkWithoutLatestStartsAtZero`,
  `TestN96_MovedInAboveWatermarkCounts`,
  `TestN96_WatermarkForgottenOnLeave`,
  `TestN96_WatermarkForgottenOnRestart`,
  `TestN96_WatermarkAfterAccountChange`,
  `TestN96_WatermarkDroppedWithEvictedRoom`,
  `TestN96_JoinedThreadWatermarkFromRecord`,
  `TestN96_ReadRoomReadCursorStartsAtPosition`,
  `TestN96_ReadRoomWithNothingLoadedAtJoin`,
  `TestN96_ReadRoomOtherLogAtJoinDuringWait`,
  `TestN96_ReadRoomCursorAfterRestartedLog`,
  `TestN96_ReadRoomLiveBeforeRecovery`,
  `TestReadRoomHeldCountsWithoutRooms`, and N127's tests. The divider
  after a restart also moves past your own messages after the saved
  cursor (N128).

### N97. When the room in view counts as read (design §4.5)

Design §4.5 moved `R` to the newest message drawn in the pane, so that
reading through a room marks it read as it goes. The web client marks a
room read only when its latest message is on screen, and then up to it
(apron-web, `read-action.ts`).

- Question (ours): which rule, and does the author line of the newest
  message alone, or with a reply's quoted line, count as the message on
  screen?
- Interim, as the web client (the M2.2f mockup, decision 5A): `R` moves
  only when a row of the room's newest message is drawn, while the
  terminal is attended and the room was chosen by input; then to that
  message. Reading through the middle moves nothing.
- Decided by the user (2026-12-30, fix-space-skips-tall-lines): the row
  must be one other than the message's author line and a reply's quoted
  line (`↪`), which is another person's text, and not under the row that
  counts newer messages, in every mode; before, any row did. `Space` can
  leave those lines alone on the pane's last rows, with none of the
  message's own text seen. This is stricter than the web client's rule,
  which asks only that the message is on screen. The same holds for an
  edited message that mentions you (N99). In a pane of one row the author
  line and the quoted line still count
  (`TestN97_OneRowPaneAuthorLineCounts`).
- The web client's other rule, that a visible window marks read without
  focus, is not followed: a terminal cannot tell that it is visible, and
  [UX-6, V-UX-6] ask that a phone app in the background marks nothing read.
  To be revisited after feedback.
- Code: `internal/ui/unread.go` (`readCurrent`, `drawn`).
- Tests: `TestN97_ReadOnlyWhenNewestDrawn`,
  `TestN97_AuthorLineAloneNotRead`, `TestN97_OneRowPaneAuthorLineCounts`.
- M2.4b: `R` no longer moves when the room is held back at rows not loaded
  (N120), and it also moves on purpose: `/read`, `/read all` and the menu's
  `Mark read past them` on a gap, older or failure row (the key `m` went in
  slice M4.1e3) mark a room read without drawing it, attended or not (design
  §4.5, "Marking read on purpose").

### N98. What a room shows when its count is a lower bound and nothing held is unread (design §4.5, §8.4)

Design §4.5 says that a room in failed mode always shows `+`, and the
M2.2f mockup draws `(2+)` for mentions. It does not say what a room with
a lower bound and no unread message held shows (`0+`), nor whether `●`
takes a `+`. A reconnect whose recovery fails is the common case:
messages may have been missed, and the room looks read.

- Question (ours): what marks a room whose count is a lower bound of 0,
  and an unread room without mentions whose count is a lower bound?
- Interim: no mark for the first, `●` for the second; only the mention
  count takes the `+`. The failed row in the pane (M2.2e) says that
  history is missing. To be decided with the failed mark of
  design §8.4 (M2.4).
- Code: `internal/ui/unread.go` (`markOnly`).
- Tests: `TestN98_LowerWithNothingUnreadHasNoMark`.

### N99. A mention added by an edit to a message at or below `R` (§4.4, §4.6; design §4.5)

§4.4 says that a save "mentions only the users that it adds to
`mentions`", so an edit can mention someone new. The read cursor counts by
`message_id > R` (§4.6), so an edit to a message already read that adds a
mention of me is not counted, and is not shown as a mention.

- Question (upstream, clarification needed): does a mention added by an
  edit to a read message make the room unread, or notify? The bell of
  M2.2f2 needs the answer.
- Interim (M2.2f1): not counted; the message stays read.
- Interim, decided by the user for M2.2f2 (2026-12-05): a **live** edit
  that adds me to the mentions of a message at or below `R` rings the
  bell (design §8.11) and counts as an unread mention until that message
  itself has been drawn while in view (the UI says so, `ReadEdited`); a
  read of the room does not clear it, and `R` stays where it is.
  `ReadEdited` carries the epoch of the view the message was drawn from
  (N3, 2026-12-26): the UI sends it only when that is the epoch of the
  room's last `Unread`, and the session drops it when the room's epoch
  is another by then, so a message of a gone log or account clears
  nothing. Within one epoch it can still go unseen: the `Unread` can
  come up to `ViewEvery` (33 ms; longer while an editor has the
  terminal) before the view with the new text, and the message drawn
  with its old text reads it; so can a call made just before a new
  user_id of the same account (N70), for an edit just after it. The room
  opens at the oldest such message. In the room in view, the edit rings
  while that message is not drawn. An edit that takes the mention away
  again, or a tombstone, takes it back, and so does another user_id. A
  recovery's snapshot does not count: what was there at the last read is
  not known; nor does an edit to a message not held, so a mention added
  by an edit of an older message that an unopened thread does not hold
  marks nothing (fix-thread-edit-unread, N96's watermark; before it, the
  edit counted the message as unread). An edit that adds you as a direct
  room's first change after the first Live, when the room has no read
  state yet, starts the room at its watermark and notes the mention, so
  it rings and marks (`TestN99_EditedMentionAsFirstChangeOfDirectRoom`);
  a direct room settled as joined keeps them too
  (`TestN99_EditedMentionSurvivesSettleJoined`). The store still counts
  by `message_id`; the session keeps these messages beside it.
- Code: `internal/store/unread.go` (`unread`), `internal/client/bell.go`
  (`liveApply`), `internal/client/unread.go` (`editMention`),
  `internal/ui/unread.go` (`readCurrent`, `open`).
- Tests: `TestN99_MentionAddedBelowRNotCounted` (store),
  `TestN99_EditMentionBelowRRingsAndIsUnread` (client),
  `TestN99_EditedMentionOpensAndReads` (ui),
  `TestN99_EditedMentionClearsOnlyWhenDrawn`,
  `TestN99_EditedMentionsGoWithUserID` (client),
  `TestN99_EditedMentionCountsAsMentionOnly`,
  `TestN99_SwitchInSelectionSelectsEditedMention`,
  `TestN99_SwitchLateSelectsEditedMention`,
  `TestN99_LateSelectionEndsWithOnlyEditedMention`,
  `TestN99_SwitchInInputPlacesEditedMention`,
  `TestN99_ReadKeepsEditedMentionCount` (ui),
  `TestN99_EditedMentionInDirectRoomSurvivesOpening`,
  `TestN99_EditedMentionAboveSavedCursorCountsOnce`,
  `TestN99_EditedMentionOfMessageNotHeldInDirectRoom`,
  `TestN99_EditedMentionAsFirstChangeOfDirectRoom`,
  `TestN99_EditedMentionSurvivesSettleJoined`,
  `TestN99_EditMentionStartsDirectRoomOnlyWhenLive`,
  `TestN99_EditedReadOfOldLogDropped`,
  `TestN99_EditedReadOfOldAccountDropped` (client),
  `TestN99_EditedMentionWaitsForTheViewOfTheUnreadsEpoch`,
  `TestN99_EditedMentionDrawnIsReadByTheSession`,
  `TestN99_EditedMentionAuthorLineAloneNotRead` (ui).
- M2.2f4: the status record in the terminal counts such a message as a
  mention only (`Unread.EditedMentions`): with mentions left out of
  `notify_about` it counts nowhere, as it rings nowhere, even in a
  private room (found by the spec review).
- M3.11a: the window title counts what the record counts (`statusCounts`),
  such a message as a mention only too (`TestTitleUnreadIsRecordSum`).
- M2.4h: a room opened in selection mode selects that message (B3), also
  once a view brings it; when it is the only unread one, the first view
  decides, since a trim may have taken it (found by the spec review).
  A room opened from the input waits for that view too, and places the
  message in view with the input keeping the keys
  (fix-ctrl-k-reads-at-once).
- M2.4b: marking a room read on purpose (`/read`, `/read all`, `Mark read past
  them` on a gap, older or failure row; design §4.5) clears its edited mentions
  without the message being drawn (`TestMarkReadRoom`).
- M3.8a1: a read cursor the server sends (§4.6) does not clear them: it
  does not say that you saw the edit (`TestServerCursorEditedMention`).
- M4.5a: while you are away such an edit sends a banner, `Ada mentioned you`,
  with the message's author (N208). A message that gave a banner before, as
  one in a room you joined, gives a second one then; neither is taken back.

### N100. What a history load rings for (design §8.11; §4.9.2)

Design §8.11 rings for **live** messages, and once for a recovery that
found mentions. The spec's triggers (§4.9.2) are for push, which the
server sends whatever the client saw; it says nothing of what a client
that was away for a while rings for when it comes back.

- Question (ours): what rings once a history load brings messages that
  did not come live?
- Interim, decided by the user in the M2.2f2 review (2026-12-05): a
  recovery after the first (a reconnect, a retry, a restart) rings once
  per room when it ends with more mentions, or more unread messages, than
  when it started: the ring carries mentions, private, and joined as they
  apply, and the chosen triggers (`notify_about`) decide (replies stay
  out: their target may not be held). The first load of a room joined
  while running rings once for what it holds (N96 counts it all unread).
  The first load of a room at start rings nothing: it counts as read,
  or as unread from the saved cursor (N96), and rings nothing either way.
  A recovery cut short by losing its track (a connection without
  history or without a listing) ends there, so that it does not ring
  later for what rang live meanwhile (found by the reviews). Pause, `dnd`
  and room mutes that the server sends silence these too (§4.5).
- A thread is private when its own record or its room's says so, as the
  web client (`notify-scopes.ts`).
- Code: `internal/client/unread.go` (`missed`, `ringMissed`),
  `internal/client/bell.go`.
- M2.2f4: the status record in the terminal counts what is unread, not
  what rang: a reply to you that a recovery brought counts as a reply
  when its target is held then, though the recovery's ring leaves replies
  out. Whether a message is a reply is decided when it is counted, from
  what the store holds then: a reply that came before its target (a bare
  `reply_to`, a page applied first) counts as a plain message, and a
  reply to a message of yours deleted later stays a reply, until the
  reply itself changes or the room is read (found by the spec and code
  reviews).
- Tests: `TestN100_MissedRingsOnce`, `TestN100_MissedPrivateRings`,
  `TestN100_MissedCountsEachMessage`,
  `TestN100_JoinedRoomRingsOnce`, `TestN100_MissedNotStaleAfterUntrack`,
  `TestN100_MissedReplyCounted`,
  `TestN100_JoinedWhileDisconnectedIsAFirstLoad`.
- M4.5c (B3, B4; it replaces the words of M4.5a's B13): the banner of a
  recovery is counts, as `2 mentions, 5 private messages while disconnected`,
  and that of a joined room's first load the same without the end
  (`Notify.FirstLoad`), also for a room that someone added you to while the
  connection was down, which the next listing shows. Neither names anyone.
  `Notify.Messages`, `Notify.Mentions` and `Notify.Others` (the messages that
  are no mentions) count, message by message, what is unread and was not when
  the recovery started, so a deletion takes nothing off them, and an unread
  message that an edit made mention you is a mention alone. A join's first
  load counts all that is unread in the room then. One that stopped
  counting and counts again is in them only where the room's count had fallen
  below its start. The
  banner counts each message once, with only what `notify_about` has; its
  kinds come from these counts and `Notify.Private`, not from the ring's
  triggers, which are of the room's net counts and still decide whether a
  banner goes.

### N101. What the saved read cursor is keyed by, and how long it lives (design §6.2)

Design §6.2 gives state.json a `read` per room and `active_room`, by
user_id, and drops `C0` for rooms not listed; it does not say how long a
`read` lives. The spec has nothing on a client's own saved state.

- Question (ours): which saved `read` and `active_room` stay, and when do
  they go?
- Interim (M2.2f3): `read` is keyed by room_id alone, threads included (as the
  §6.2 example). It stays through leaving the room (§6.4 "Leaving") and is never
  pruned, so the file grows with the rooms you visit, up to the 4 MiB limit,
  past which other user_ids' entries go first, then the signed-in user's
  rooms with the longest ids lose theirs (N139). It only moves
  forward: a saved `read` above the room's ids (a log with lower ids, the newest
  message deleted) places no divider and waits until the room passes it. A room
  whose log started over (N3, `RoomRestarted`) forgets it (found by the code
  review). The same account under a new user_id (N70) takes the old entry when
  it has none; a removed account's entry (N71) stays, and a new account given
  its user_id (N94) would get its dividers and last room, which counts nothing
  and sends nothing. A server that never connects in a run keeps its
  `active_room`, so with several servers the next start may restore that one.
  The last run's room is named to its session before the listing; if it is gone,
  the session keeps it marked opened (N91) for the run, which matters only if
  you rejoin it as a thread.
- D-M1 of the M2 design review (2026-12-16): the session saves and
  forgets `read` and makes the copy for a new user_id; the UI saves only
  `active_room`, and gets each room's saved `read` in its `Unread` event
  (`Saved`). The rules above are unchanged. A second UI process, which
  writes nothing, keeps the `read` its session saves in memory for the
  run (the user's decision, 2026-12-16), and so do a process whose
  state.json did not open and a guest new on each connection (found by
  the spec review): after an eviction or a reconnect as the same user_id,
  their rooms start from this run's reads, as in the first process. An
  account change drops them, as it drops the file's. A Read names the
  user_id the UI made it as, and the session drops one of another
  account (found by the spec review: the UI may still draw the previous
  account's events). A Read or mark dropped for its epoch (N3) saves
  nothing.
- Looked at again with M3 built, 2026-12-28: kept. A cursor the server
  sends is saved as a `read` too (M3.8a1); checkpoints are saved beside it
  and forgotten when the room is left (M3.1a).
- Code: `internal/client/saved.go`, `internal/ui/state.go` (the divider),
  `cmd/apron-tui/state.go`.
- Tests: `TestN101_RestartForgetsSavedRead` (client and ui),
  `TestN101_SavedReadAboveRNotLowered` (client and ui),
  `TestSavedReadsKeptAcrossReconnect`, `TestSessionSavesMarkedRooms`,
  `TestSessionSavesNothingForNewGuest`,
  `TestStateSecondProcessKeepsReadsInMemory`,
  `TestN101_NoWriteKeepsThisRunsReads`,
  `TestSessionReadOfAnotherAccountNotSaved`.

### N102. When the mutes sent after a sign-in are all in (§4.5.4, §4.5.3)

§4.5.4 says that at each sign-in clients drop the mutes they kept, and
that after the `auth` result the server sends one `status` notification
for each mute in effect. It gives no end to that list: a client cannot
tell "no mutes" from "the mutes have not come yet".

- Question (upstream, clarification needed): how does a client know that
  the mutes of a sign-in are all in? Do they come before the server's
  reply to the client's next request (here `room_list`), or is there a
  marker?
- Interim (M2.2f4): from the sign-in until the connection is Live (after
  the listing's reply, and the rooms' recovery requests are sent), the
  session keeps the dnd/mute state and the rooms' mutes it last told the
  UI (`Quiet`, `RoomScope`); the bell already uses the state as it comes.
  So a reconnect while everything is muted does not show the status
  record's counts for a moment, which Rex could flag on the tab (found by
  the spec review). Mutes that come later still apply when they come.
  The Preferences overlay (M2.2h1) shows a server's dnd, pause and
  muted rooms only once the sign-in is Live, and says "Not known until
  the connection is live" before; while disconnected it shows the last
  known values, marked "As of the last connection" (found by the spec
  review). A server frame without `status` during the hold clears the
  mutes (N159), and the cleared state goes out at Live. So do the mutes
  that the first frame to list `status` puts in force during the hold
  (N159 (c), `TestN159_HeldListedBeforeLive`).
  A new session, after a sign-in from the UI, keeps nothing of the old
  one's: from its start the UI has nothing silenced and the chosen status
  not known, and the Preferences say "Not known until the connection is
  live" (before its sign-in is in too, on a server signed in to before). A
  pause still in force shows once it is Live. A `dnd` still in force shows
  from the sign-in in the status bar and on the server's heading, which
  read the status that `you` carries, and once Live in the status record
  and the Preferences.
  The window title (M3.11a, `title_unread`) counts what the record counts
  (`TestTitleUnreadIsRecordSum`), so at a start or a sign-in it may show a
  number for a moment before the mutes are in; nothing waits to avoid it.
- Code: `internal/client/loop.go` (`sessionState.holdScope`), set in
  `internal/client/signin.go` (`authResult`, `goLive`),
  `internal/client/unread.go` (`syncUnread`), `internal/ui/signin.go`
  (`connect`), `internal/ui/prefs.go`.
- Tests: `TestN102_MutesKeptOverSignIn`, `TestPrefsServerKnown`,
  `TestN102_StatusDroppedBeforeLive`, `TestN102_StatusFrameAgainBeforeLive`,
  `TestN102_QuietToldAtNewSignIn`, `TestQuietForgottenAtNewSignIn`,
  `TestStatusForgottenAtNewSignIn`, `TestRecordCountsAfterNewSignIn`,
  `TestPrefsNotKnownAfterNewSignIn`, `TestQuietKeptWithoutNewSession`.

### N103. Whether a timed mute ends by the client's clock (§4.5.3)

§4.5.3 gives `mute` as `true`, `false`, or a positive number of seconds,
says "Servers without timed mutes treat seconds as `true`", and "When a
mute ends or is cleared, they send `mute: false`". It does not say what
a server without timed mutes sends back in its `status` notification
(the seconds asked, or `true`), nor whether a client ends a timed mute by
its own clock or waits for `mute: false`.

- Question (upstream, clarification needed): if a server echoes the
  seconds but keeps the mute, a client that counts down rings and shows
  the room as unmuted while the server still holds its notifications
  back. Should clients wait for `mute: false`?
- Interim (M2.2f2, shown in M2.2h1): the client ends a timed mute by its
  own clock, counted from when the seconds arrived (capped at 366 days,
  shown as no end), and applies `mute: false` when it comes.
- Observe on apron-go/11 and the demo: what a timed mute echoes, and
  whether `mute: false` arrives at its end.
- Observed (M2.2h3, 2026-12-06): aprond at `3b08304` (`agent`
  apron-go/11) echoes `{"mute":2}` for a 2-second pause, before the
  `{}`, and sends `{"mute":false}` when it ends, 2 s later (its source:
  `muteEnded`). Not yet seen on the demo.
- M3.11a: the window title counts the same, and a timed mute or pause that
  ends changes it then, also with no record (`TestTitleUnreadMutes`).
- Code: `internal/client/bell.go` (`statusNotice`, `mutes`),
  `internal/ui/prefs.go` (`endOf`).
- Tests: `TestN103_TimedMuteEndsLocally`.

### N104. A mute on a thread, and what a muted room's threads show (§4.5.3)

§4.5.3: with `room_id`, a mute "applies only in that room and its
threads". It does not say whether `room_id` may name a thread, nor
whether a thread's own mute can outlast, or be cleared apart from, its
room's.

- Question (upstream, clarification needed): may a client mute a
  thread by its own `room_id`, and how does that combine with its room's
  mute?
- Interim (M2.2f2, M2.2h1): a thread is muted while it or its room is
  (the later end of the two). The Preferences list only the rooms that
  carry a mute: a thread of a muted room is not listed, unless its own
  mute lasts longer; a thread muted on its own is listed as
  `#room › thread` (found by the spec review and its re-check).
  The session's `RoomScope` tells a thread's own mute (`Own`) from its
  room's since slice h3: the sidebar marks a thread with its own mute,
  dims one muted with its room, and `m` on the latter offers only to
  unmute the room, which unmutes its threads, as the web client does.
  `/unmute` there does the same, and `/mute` there is refused with
  `<thread> is muted with <room>: /unmute unmutes the room` (M3.1b3,
  2026-12-16).
- Code: `internal/client/bell.go` (`sendScope`), `internal/ui/prefs.go`
  (`mutedRooms`), `internal/ui/localcmd.go` (`muteLine`).
- Tests: `TestN104_ThreadsOfMutedRoomNotListed`,
  `TestN104_ThreadOwnMuteApartFromRoom`,
  `TestN104_UnmuteLineUnmutesTheRoom`.

### N105. The `Content-Type` of an upload's `PUT` (§4.8.3, §4.8.4)

§4.8.3 says that the sender sends the content "as the body of an HTTP
`PUT`", and §4.8.4 that the server SHOULD add `og` describing the file.
Neither says whether the sender gives the file's type, or whether the
server finds it itself. The type matters: it decides whether the server
offers `og.image`, and how a browser treats the file when a reader opens
`url`.

- Question (upstream, clarification needed): should a client send
  `Content-Type` with the `PUT`, and may a server trust it?
- Interim: send `Content-Type` from the file's extension, without regard to
  case, through a table built into apron-tui (`png`, `jpg`, `jpeg`, `gif`,
  `webp`, `heic`, `heif`, `pdf`, `txt`, `log`, `md`, `json`, `csv`, `zip`,
  `gz`, `mp4`, `mov`, `webm`, `mp3`, `m4a`, `wav`, `ogg`), not the system's MIME
  files, which differ between machines. No `charset` is given. An unknown
  extension sends no `Content-Type`, so the server can sniff.
- Answered in part by `ext:media`: a file's type is the `Content-Type` of
  its write, and a server that lists the types it accepts refuses another
  with 415. So there a client sends one. A file whose extension we do not
  know, sent without one, may match no pattern: settled for now (slice
  M4.2a1): it is refused only by the `*/*` pattern's `max_bytes`, or where
  `upload` is an empty object, which accepts nothing. Otherwise the server
  decides, with its answer to the write.
- Also open: §5.4 has the server forbid content sniffing for live text
  only; nothing says how uploads are served, which is why "may a server
  trust it" matters.
- Observed: aprond at `3b08304` (`aprond/embeds.go`, `writeUpload`) uses
  the header's type and sniffs the first bytes when there is none. To
  observe: the demo and apron-go/11.
- A HEIC photo goes as a JPEG (slice M4.2b4), with `image/jpeg`; one that
  can't be converted and is sent as it is goes with `image/heic` or
  `image/heif` (`TestHEICAsItIs`).
- Design §8.7.
- On screen (slice M4.2a4): a type the newest frame's limits don't take is
  refused before the question, `<name>: the server doesn't take this type
  of file (<type>)`, the brackets left out for a file of no known type
  (`TestN105_UploadRefusedByLimits`).
- Code: `internal/sendfile/type.go`, `internal/proto/upload.go`
  (`UploadLimits.Check`), `internal/ui/upload.go` (`uploadLimits`).
- Tests: `TestN105_ContentType` (`internal/sendfile`),
  `TestN105_UploadLimitsUnknownType` (`internal/proto`),
  `TestN105_UploadRefusedByLimits` (`internal/ui`), `TestHEICHead` (`heif`,
  `internal/sendfile`), `TestUploadHEIC` and `TestHEICAsItIs`
  (`internal/ui`).

### N106. An upload limit learned only after the message is published (§4.8.3)

The server's limit on an upload is not in `server` or anywhere before the
write: the client learns it from the error status of the `PUT` (§4.8.3: an
error status with a plain-text reason). By then the message is published,
and §4.8.3 says that the snapshot after a failed upload "has no embed". A
message sent with no caption is left with no text and no embed.

- Question (upstream, clarification needed): should the server advertise
  its upload limit, or remove a message that is left empty when its only
  upload fails?
- Answered in part by `ext:media`: a server that lists it can give, in
  `server.ext.media.upload`, the largest size (`max_bytes`) and the accepted
  types of an upload (by its `Content-Type`, N105), so a client can refuse
  such a file before it publishes the message. Still open: a server that sends
  no `upload` there, the limits it has no field for (a total per message, the
  time a write may take), and a message left empty by an upload that fails for
  another reason.
- Interim: the client acts on the server's snapshot of the embed, not on the
  `PUT` alone. When a failed upload, or a `write_url` refused by origin (N23),
  would leave the message with no text and no embed, the message is deleted
  (`message {message_id, room_id, reply_to?, deleted: true}`, with `edit`;
  built, M4.2a8); for one with a caption nothing is sent, as the server takes
  the file's card away (the user, 2026-12-30). Without `edit` an empty message
  stays; the failure row says why the file was not sent. Trying again posts
  the file as a new message (built, M4.2a9;
  `TestN108_TryAgainIsNewMessage`). Design §8.7, steps 7–9.
- Built (slice M4.2a1): the limits of `ext:media` `upload` are read; the
  most specific pattern that matches the type decides, alone. The look before
  each write came with M4.2a2 (below), the deletion of an
  emptied message with M4.2a8.
- Asked of the server too: a total per message among the limits it
  announces. aprond holds 20 MB of files for one message by default
  (`--upload.max-message-mb`; pictures are not held to it at the end) and
  announces nothing: it refuses a write over what is left of it before a
  byte is sent, but one that fitted when it started only at its end (source
  at `b9ca7aa`, 2026-12-31; `TestIntegrationSeveralFiles`). apron-tui sends
  the files of a message one after another (M4.2b2) and ends each as its own
  `PUT` does.
- Malformed limits, on which `ext:media` says nothing (slice M4.2a1): a
  pattern that is no type, `type/*` or `*/*` is passed over, and where only
  such ones are given there are no limits. So `"upload": {}` takes no file,
  while `"upload": {"bogus": {}}` limits nothing, though "The server accepts
  only the types that match a pattern" reads the same for both: a mistake in
  the list should not stop every upload, and the server still decides. Limits
  that are no object, or a `max_bytes` that is no number of 0 or more, set no
  limit for their pattern; of two patterns that differ only in case, the
  smaller limit counts.
- The user, 2026-12-29: trying again always posts the file as a new message,
  so a retry adds no `upload` to the message by a save (Design §8.7, step 8;
  built in M4.2a9, which looks at the limits as `/upload` does;
  `TestUploadAgainOpens`).
- Built (slice M4.2a2): the newest `server` frame's limits are looked at
  again before each write of a message with a file, and before the join of
  one that joins first. One that no longer fits fails with the limits' error
  and nothing is sent, except where a write under its current `id` got no
  answer and may have run: it goes with that `id`, so that the result it may
  already have comes.
- On screen (slice M4.2a4): a file over the limit is refused before the
  question (`<name> is too large for the server: at most <size>`, the size
  rounded down), and again at the `y`; a row the newest frame refused says
  `failed: too large for the server now, at most <size>` or `failed: the
  server doesn't take this type of file now`; a refusal of the write says
  `<name> was not sent: the server says 413: <its reason>` in a red row
  until `d`, and in the status bar when Design §8.7, step 6, says so
  (slice M4.2a7; `TestN106_UploadWriteFails`, `TestUploadFailWords`).
- Several files (slice M4.2b3, `docs/briefs/M4.2b3.md`): the unsent row of a
  message the newest frame refused names the first file that does not fit,
  `failed: b.png: too large for the server now, at most <size>` or `failed:
  b.png: the server doesn't take this type of file now`, the name cut to 64
  cells; with one file the words are as above (`TestN106_RefusedFileNamed`).
- Each attached file (slices M4.2b1 and M4.2b5) is held to the limits when it
  is attached, at `Enter` and at the `y` of the question before the send
  (`TestN106_AttachedLimitsAtEnter`, `TestN106_SeveralLimitsAtEnter`).
- Code: `internal/proto/upload.go`, `internal/client/outboxstep.go`,
  `internal/ui/attach.go` (`attachStops`).
- Tests: `TestN106_UploadLimits`, `TestN106_UploadLimitsMalformed`
  (`internal/proto`), `TestN106_LimitsBeforeTheWrite` (`internal/client`),
  `TestN106_UploadWriteFails` (`internal/ui`),
  `TestN106_EmptiedMessageDeleted` (`internal/client`, the message left
  empty), `TestN106_RefusedFileNamed` (`internal/ui`).
- Built (slice M4.2a8, `docs/briefs/M4.2a8.md`): the message left with no
  text and no file is deleted once, when its snapshot lacks the upload, or at
  once where the write never started, and only while the snapshot is known to
  be current. What you do with the message goes first. Design §8.7, step 9.
- Observed (aprond source at `3b08304`): `413` with `This upload is
  limited to N bytes` (20 MiB by default, and a total per message); a
  message emptied by a failed write is published again with no embed and
  is not deleted; a write must start within 5 minutes and be read within
  15, two more limits a client learns only by failing (slow uplinks from
  the Pi). To observe: what the demo does with an emptied message.
- Design §8.7, §8.12.

### N108. Does a save that adds an `upload` embed get `write_url`? (§4.8.2, §4.8.3, §4.4)

§4.8.2: an embed without `embed_id` in a save is new. §4.8.3: "The result
of the `message` or `command` lists" the new embeds with `write_url`, and a
save is a `message` request. But §4.4's only example result of a save is
`{"message_id"}`, and no example shows a save that adds an upload.

- Question (observe): does the result of a save that adds an `upload`
  carry its `write_url`?
- Interim: no such save is sent. Trying a failed upload again, or one whose
  result had no `write_url` (N18), always posts a new message (the user,
  2026-12-29; Design §8.7, step 8; built in M4.2a9, `Try again` in the failed
  upload's red row). The earlier interim, a save that adds the embed again, is
  dropped.
- Observed: aprond source at `3b08304` takes the same path for a new
  message and a save (`aprond/messages.go`), so yes. To observe: the demo
  and apron-go/11.
- Tests: none for such a save, as none is built;
  `TestN108_TryAgainIsNewMessage` (`internal/ui`) pins that a try posts a new
  message, and `TestAttachTryAgain` that one with an attached file (M4.2b1)
  is tried the same way.

### N109. When a write has failed, and when its last snapshot comes (§4.8.3)

§4.8.3: "If a write does not start in time, or the write of an upload
fails, that snapshot has no embed", and "The server finishes each write
exactly one time. It then publishes a snapshot". It does not say whether a
`PUT` aborted in the middle of its body is a failed write, nor how long
"in time" is, so a client cannot bound its wait for the last snapshot.

- Question (upstream, clarification needed): is an aborted `PUT` a failed
  write, published at once without the embed? Is there an upper bound for
  "in time"?
- Interim: no row waits for the snapshot: a write ends as its `PUT` does (the
  user, 2026-12-30; Design §8.7, steps 6 and 7). A cancel ends the request
  (the connection is closed with the body unfinished) and the client sends
  nothing else (M4.2a3): the message and its caption stay, and the card goes
  when the server's snapshot takes it away. A snapshot that shows the file
  after all takes its failure row away, and a message left with no text and no
  file is deleted (built, M4.2a8: `TestN109_LaterSnapshotTakesFailureBack`,
  `TestN106_EmptiedMessageDeleted`; where no snapshot comes, the row stays
  until `d` and the message as it is). `send` waits 30 s. aprond's source has
  a 5-minute start limit.
- Several files in one message (slice M4.2b2, `docs/briefs/M4.2b2.md`):
  "in time" has no bound in the spec and aprond's is 5 minutes from the post,
  so the files are written one after another and all that still wait start a
  minute after the result (the user, 2026-12-31;
  `TestN109_SeveralFilesStartWithinAMinute`).
- Code: `internal/client/upload.go` (`CancelUpload`, `startNext`),
  `internal/client/followed.go`.
- Observed: aprond at `b9ca7aa` publishes the message again, without the
  embed, once a `PUT` cancelled in the middle of its body ends
  (`TestN109_CancelAgainstAprond`, 2026-12-30). A `PUT` refused for its size
  ends the same way (`TestUploadOutcomeAgainstAprond`, `-tags integration`,
  2026-12-30). To observe: the demo, and a
  cancel before the request headers are written.
- Tests: `TestN109_CancelSendsNothing`,
  `TestN109_LaterSnapshotTakesFailureBack` (`internal/client`),
  `TestN109_CancelAgainstAprond` (`-tags integration`).

### N110. A `status` request's `{}` without the `status` notification (§4.5.3)

§4.5.3: "The server replies `{}` when it applies the change", "Servers
send each change to the mutes of the user to all connections of the
user, as `status`", and "Clients apply a `status` that they receive as
their own setting". Its example sends the `status` notification before
the `{}`. It does not say whether the notification must come before the
reply, nor whether a request that changes nothing (a mute already in
effect) is sent back too.

- Question (upstream, clarification needed): must the server send the
  `status` before the `{}`? Is a request that changes nothing echoed?
- Interim (M2.2h3, the mockup's decision 3B): only the `status` that
  comes back changes the screen. A `{}` without it changes nothing on
  screen; the debug log notes it, and the status bar's `asking…` goes.
  Taking `{}` as applied would guess, and guess wrong for a timed mute on
  a server that keeps it as `true`.
  "Came back" is any `status` for the same room (or for everything)
  before the `{}`, this request's or another client's: the screen shows
  what the session holds either way. A `status` that comes after the
  `{}` still changes the screen, with no notice.
- Observed (2026-12-06): aprond at `3b08304` (`agent` apron-go/11) sends
  the `status` before the `{}`, also for a second request with the same
  mute (its source: `applyStatusLocked` always sends it); observe the
  demo.
- Code: `internal/client/mute.go` (`muteReply`), `internal/ui/mute.go`
  (`muteResult`).
- A switch to another account (§3.3.3) while a request with mute waits:
  its echo set the previous account's mute, which the switch drops, so
  its `{}` reads as not echoed too (from `fix/status-drop-keeps-mutes`).
- Tests: `TestN110_ResultWithoutStatusChangesNothing` (client and UI),
  `TestN110_AnotherAccountReplyNotEchoed`.

### N111. Values in `server.status` beyond `dnd` and `invisible` (§4.5.1, §4.5.2, §3)

§3.1: `status?: string[]; // optional chosen status values accepted`.
§4.5.1's table has four chosen statuses, `online`, `dnd` (optional),
`invisible` (optional) and `""`, each with the shown status for each
presence. "`server.status` lists the optional values that the server
accepts as a chosen status. [...] Servers always accept `online` and
`""`, and do not list them." "Clients offer only the listed optional
values." §4.5.2: "Clients show an unknown `status` value as unknown,
with the value." §3: "Display values, such as a status or a role, are
free text. The prefix does not apply to them."

It does not say whether a server may list a value other than `dnd` and
`invisible`, such as `away`, and if it does, what others see for it when
the user is idle or offline (the table has no row for it).

- Question (upstream, clarification needed): are the optional values
  only `dnd` and `invisible`? If others are allowed, what is their shown
  status for each presence, and should a client offer one it does not
  know?
- Interim (M2.2h5, the user's choice on its mockup, 2026-12-06): the
  status menu offers `online`, `""`, and `dnd` and `invisible` when
  listed; any other listed value is not offered (nor `online` or `""`
  listed again). A value received in `you` that this build does not know
  is shown as `unknown: <value>`, through `sanitize`, and the menu marks
  none.
- Observed (2026-12-06): aprond at `3b08304` lists `dnd` and `invisible`
  and stores `""` for any other chosen value (its `status.go`).
  benchchat, a benchmark server in the same repository
  (`apron/internal/benchchat`), lists `online` and `away`: an
  implementation that reads the list as open, and that also lists
  `online`. Observe the demo.
- Code: `client.Takes` (`internal/client/status.go`, which cites N111), used by
  `SetStatus` and the status menu (M2.2h5).
- Tests: `TestN111_OnlyKnownOptionalValuesOffered` in `internal/client` (not
  taken, nothing sent) and `internal/ui` (not offered in the menu).

### N112. A `you` without `status`, or with `null`, in `me`'s result (§3.3.1, §4.5.2, §1.2)

§3.3.1: a `you` in a result is complete, and "Clients replace the kept
object with a complete object"; "`null` is an ordinary value". §4.5.2:
"Complete user objects carry `status` also when it is `offline` or
`""`"; "A user without a `status` has no known status". `status` is a
string.

So a `me` result's `you` without `status`, on a server that lists the
`status` capability, breaks the rule for complete objects; read strictly,
it would leave the status not known. And `"status": null` is outside the
type.

- Question (upstream, clarification needed): may a `me` result's `you`
  leave out `status`, and if so does it clear the chosen status or leave
  it as it was? What does `"status": null` mean, if anything?
- Interim (M2.2h5; the mockup's decision 5A, only the `you` that comes
  back changes the screen): a `me` result without `status` keeps the
  status held, and nothing changes on screen (debug log); `auth`'s `you`
  without it at sign-in leaves the status not known (§4.5.4 drops the
  previous). `null` is taken as `""`, shown as None, in `me`'s result,
  `user`'s `you`, and at sign-in alike, once it is in force: while the
  server frame lists no `status` it is held or ignored as any other
  (N159 (c)). Re-asking after no answer in 30 s
  sends a new `id`, not §1.2's retry with the same one: `me {status}` is
  idempotent, as h3's mutes (N110).
- Observed (2026-12-06): aprond at `3b08304` carries `status` in each
  `me` result (the M2.2h5 hand check: every choice came back). Observe
  the demo.
- Code: `statusReply` (`internal/client/status.go`, which cites N112).
- Tests: `TestN112_MeResultWithoutStatusKeeps`,
  `TestN112_SignInWithoutStatusNotKnown`.

### N113. `retry_after` in reply to a write (§1.1, §1.2, §4.5.3)

§1.1 gives `retry_after` as "rate limited; `data.retry_after` is a delay
in seconds", and says what a client does only after the id-less one
(wait before it reconnects; N61). §1.2: "A retry SHOULD keep the same
`id`, `method`, and `params`, also across reconnects", and a duplicate is
not executed again: its result "shows the current state". Only §4.5.3
says of its own request that after an error "nothing changes".

Three things are not said for a `message` post (or any other write)
answered with `retry_after`:

1. Was the request executed? Nothing says an error reply means no
   effect, outside §4.5.3.
2. Does a server that deduplicates remember the `id` of a request it
   answered with an error? If it does, the retry §1.2 asks for (same
   `id`) gets the remembered error again and can never succeed; if the
   client takes a new `id` instead, it goes against §1.2's SHOULD.
3. Does the wait belong to the connection or to the user? After a
   reconnect inside the wait, may the client send at once?

- Question (upstream, clarification needed): the three above; and
  whether `data.retry_after` may be absent, 0, or not an integer in a
  reply.
- Interim (M2.3b1; docs/PLAN.md, slice b): `retry_after` in reply to a
  `message` post is taken as not executed. The entry waits the delay,
  clamped as D§9.8, then is written again with the same `id`, method and
  params (§1.2), and holds its room's queue meanwhile (§1: a client that
  needs an order waits for the reply). The wait counts from when the
  reply came and is kept over a reconnect as the same user, like N61's;
  an identity change fails the entry (D§5.4). The 60 s rule (N4) does
  not run during the wait, since the entry has its answer; it runs again
  from the next write. An absent or invalid delay is taken as the least
  wait. The third `retry_after` in a row for one entry fails it, and a retry
  sends it again with the same `id` (the user's choice, 2026-12-08),
  once that third answer's delay is over (also the user's choice, in
  the M2.3b1 spec review). The
  row (decided in M2.3b1, design §5.4; drawn in M2.3b2): `rate limited —
  sending again in 1m 20s`, counting down, with `d` and `e` in the status
  bar when selected, a clock time past ten minutes, without the
  server's message and without a retry while it waits. A post failed by its
  third `retry_after` stays as a failed row (M2.3b2), and its keys say
  when a retry sends it: `Enter retry in 1m 20s`. A `status` or `me
  {status}` write never retries (D§5.4, D§8.14):
  they show the wait and leave the next request to the user, with a new
  `id` (D§8.14).
- Observe on apron-go/11 and the demo: whether a post is ever answered
  with `retry_after`, and what the same `id` gets when sent again after
  the wait.
- Added in the M2.3b1 spec review: item 2 also decides whether a retry with the
  same `id` can succeed after any error (`denied`, `invalid_params`). The
  fixtures' `request-errors.json` says rejected operations leave the state
  unchanged and "a later operation with a new request ID succeeds", which says
  nothing of the same `id`. Interim: a retry keeps the `id`. Observe on aprond:
  send a rejected post's `id` again.
- Code and tests: M2.3b1, `internal/client/outboxreply.go`
  (`retryAfter`) and `internal/client/outboxstep.go` (the wait's end:
  `outboxStep`, `armOutbox`); `TestN113_RetryAfterWaitsAndResendsSameID`,
  `TestN113_RetryAfterClampedAndIdentity`, `TestN113_WaitEndReported`,
  `TestN113_RateLimitedNotMaybeForOtherUser`;
  the row: `internal/ui/outbox.go`, `TestN113_RateLimitedRow`.
- Observed (M2.3b2 hand check, 2026-12-09): aprond (`3b08304`) with
  `--messages-per-minute 1` answers the second post of a minute with
  `retry_after`.
- fix/rename-lost-reply-words (2026-12-23, the user's answer to its code
  review's question): a write of any kind answered only with
  `retry_after` is not marked `MayBePosted` when an identity change
  fails it (N114), also when that answer comes after the change: it did
  not run. One with a write that got no answer keeps the mark.
  A `retry_after` after the change (to a write still in flight) is
  taken as one before it: it counts toward the three in a row, and its
  wait holds when the write's own user is back, and ends by the outbox's
  timer. The 60 s rule still runs at that sign-in, from the write, as
  for a wait that began before the change. A retry as the new user drops the
  wait. `TestN113_WaitHoldsAcrossIdentityChange`,
  `TestN113_RetryAsNewUserDropsLateWait`, `TestN113_ThirdRetryAfterLateFails`,
  `TestN113_LateRetryAfterThenHolds`.
- fix/late-command-answer (2026-12-23, the user): a `retry_after` that
  comes while an earlier write of the same entry has no answer (a retry of a
  stalled one, or a write before a reconnect) leaves that one open: it may
  have run, so the entry, of any kind, is marked `MayBePosted`, and stays
  so when that write's own `retry_after` comes later. "Earlier" is since
  the entry was made or last failed: a write a failure answered
  (`denied`), or one made as another user, does not count. Both writes
  share one `id`, so which one an answer is for is not said: taken as the
  newest (N198). A refusal such as `denied` to one of two writes counts for
  both (it follows from the params, which both share), while a `retry_after`
  to one of two marks the entry; pinned by the case "refused with one open,
  then R" of `TestN113_RetryAfterWithAnOpenWriteMayHaveRun`.
  Code: `internal/client/outboxunanswered.go`;
  `TestN113_RetryAfterWithAnOpenWriteMayHaveRun`,
  `TestN113_RetryAfterUnderReplacedID`,
  `TestN113_MarkedByRetryAfterWords`.
- Slices M3.10k1 and M3.10k2: the `room_join` that a write waits for is sent
  again with the same `id` after a `retry_after` wait and after a reconnect
  as the same user (§1.2). A retry after a failure sends a new one, as for any
  write that sets state, and so do the write behind one that the third
  `retry_after` failed and a write made once none waited.
  Code: `internal/client/joinwrite.go`; `TestN113_WriteJoinKeepsItsID`,
  `TestN113_WriteJoinNewIDAfterTheThirdWait`.
- fix-refused-actions-end: the third `retry_after` ends a move, deletion or
  reaction (an action): it leaves the outbox with no failed row and is said in
  a box, also with an older write unanswered. An edit so failed keeps its row
  and holds nothing. An action failed for a change of user stays only where a
  write of it may have run. `TestN113_ThirdRetryAfterEndsAction`.

### N114. Deduplication across a `user_id` change of the same account (§1.2, §3.3.3)

§1.2: servers deduplicate by the authenticated `(user_id, id)`. §3.3.3
lets one account change its `user_id` (`old` names the previous one).
Nothing says whether an `id` written under the old `user_id` is still
remembered under the new one, or which user a request in flight at the
change runs as.

- Question (upstream, clarification needed): the two above.
- Interim (M2.3b1, found in its spec review): a change of `user_id` is a
  change of identity for the outbox, also for the same account. Its
  entries fail and are never sent on their own; a retry sends each as a new
  operation with a new `id`; the row says it is the same account
  (`Failure.SameAccount`), so it does not read as someone else's
  sign-in. A post in flight waits for its answer (design §5.4).
- M2.3b2: the row reads `your account's user id changed`, or `may not
  have been sent` for a post written under the old `user_id`
  (`MayBePosted`, or, since fix/rename-lost-reply-words, each write
  answered `retry_after`, N113: the words are kept for it, though it did
  not run), named by the user it was made as, and offers
  `R send as @<user>`, also while the old user's `retry_after` runs
  (since M4.1e4 that is `Send as @<user>` in the menu `Enter` opens).
  A late confirmation for the old user (`Confirmed.User`) shows no sent
  row under the new one.
- M3.1d2 (found by its spec review; the text by the code reviews,
  agreed by the user, 2026-12-18): the `/leave` question of a private
  room keeps the
  `user_id` it was asked under; `y` under another one (another account,
  a guest's new identity, the same account's new `user_id`) sends
  nothing and says `nothing sent: you are signed in as another account
  now` (`TestLeaveQuestionKeepsItsAccount`).
- M4.1e4 (B17; the user, 2026-12-29): a retry says which `user_id` the
  screen showed as signed in, and which failed entries of the queue it showed as
  made as another user, by their keys (`RetryFor`). The session checks each
  failed entry that the retry would send. Where one was made as another
  `user_id` than the one signed in, or was shown as one, it sends and queues
  nothing of the retry, its other entries neither, unless the screen showed both
  the `user_id` signed in and that entry as another's. A retry of own failures
  alone, shown as one's own, is sent whatever `user_id` was shown. When it
  refuses, the bar says `not sent: you are signed in as another account now`;
  the same account's new `user_id` counts too, as for `/leave`. A write in
  flight across the change whose answer can't be read fails as the other user's,
  as a refused one does, with its own failure kept for when its user is back
  (`TestRetryForAnotherUserSendsNothing`, in `client` and `ui`,
  `TestN114_InvalidReplyInFlightIsAnotherUsers`).
- Code and tests: `internal/client/outboxidentity.go`
  (`outboxIdentity`, `otherUser`), `internal/client/outboxreply.go`
  (`refusedAfterIdentityChange`, `replyError`),
  `internal/client/outbox.go` (`retry`, `notShown`), `internal/ui/outbox.go`
  (`outRowOf`, `outboxEvent`, `retryPost`);
  `TestN114_SameAccountRenameFailsEntries`, `TestN114_OtherUserMayBePosted`,
  `TestN114_RefusedThenQueuedNotMaybe`,
  `TestN114_OtherUserWrittenMayHaveBeenSent`, `TestOutboxOtherUserNotWaiting`.
- fix/failed-post-resent (found by its second code review, 2026-12-20):
  a post written before the change and refused after it (`denied`,
  `too_large`, any error but `retry_after`) is taken as refused for the
  user it was written as. That refusal is kept, and when that user is
  back the post is failed with it again, not written again with its
  `id`. If the server ran it as the new user (`denied` because that
  user may not post there), the first user needs a retry for a post it
  could have posted: a visible failure, preferred to sending again a
  post the server refused.
  `TestN114_RefusedInFlightStaysFailedAcrossIdentityRoundTrip`.
  A `retry_after` after the change is no refusal: N113.
  A command, `/nick`, join, leave or room write refused the same way is
  taken as refused for its user too, and ends as its refusal ends it
  (its done record with the error, no entry left), so it is not
  written again; a refused command's line does not go back into the
  new user's input (added at the user's request, 2026-12-20).
  `TestN114_RefusedWriteInFlightEndsAcrossIdentityChange`,
  `TestN114_CommandErrorOtherUserFlag`, `TestCommandErrorOnEcho`.
- fix-refused-actions-end: a move, deletion or reaction never written ends at
  the change, one refused after it ends too, and neither is sent when its user
  is back. One that may have run stays as said above. A join, leave or room
  write is unchanged. `TestN114_ActionNeverWrittenEnds`,
  `TestN114_ActionWaitingEnds`.

### N115. The result of a deduplicated `message` post (§1.2, §3.5.1)

§1.2: the server does not execute or broadcast a duplicate again, and
"the result of a duplicate shows the current state". §3.5.1: the result
of a post is `{message_id}`, "the confirmation". A client that resent a
post because the first result was lost with the connection gets a result
and no broadcast. The first broadcast was lost too, unless the room's
recovery brings the record back, which it does not on a server without
`history`, nor in a room whose recovery failed. The fixtures' README
also says a client does not depend on the broadcast.

- Question (upstream, clarification needed): is "the current state" of
  a deduplicated post `{"message_id": <the original>}`? Without
  `history`, how does a client get the message it posted?
- Interim (M2.3b1, the user's choice in its spec review): the result's
  `message_id` is reported with the post (`OutboxChanged.Confirmed`,
  with `Resent` when it was written more than once, and `Held` when the
  store held the message as the result came). When it did not, b2 keeps
  the post's row as `sent · it shows here when the room reloads`, at full
  strength, until the message is in the room's view (the M2.3b2
  mockup's decision 5A), instead of dropping the row silently (design
  §5.4).
- `Held` relies on §1 Order: on the posting connection the broadcast comes
  before the result, so a store without the message as the result comes has
  missed the broadcast. A third case without a broadcast: posting to a room the
  connection has not joined (§3.5.1, §3.5.3) gives a result and no `message`;
  the sent row covers it too. A message or a reaction made in a room open to
  read joins it first (§4.2.2; slice M3.10k1, `docs/briefs/M3.10k1.md`); so do
  an edit and a deletion, and a new thread joins its parent (slice M3.10k2,
  `docs/briefs/M3.10k2.md`). A message and a new thread go at the join's
  answer; a reaction, an edit and a deletion wait for the room's row and its
  recovery too (N156). Three such writes still go without a join: one written
  once and sent again, after a drop or by a retry of `no reply yet`; one queued
  in a joined room that was left before its turn; and one sent by a retry of
  its row in the server's first room while its own room is not open. The sent
  row covers a post among them; an edit or a deletion has none.
- Observed: aprond (`3b08304`) answers the resend with the original
  `message_id` (`TestIntegrationOutbox`), 2026-12-08. Not observed yet:
  whether it broadcasts again. Observe both on aprond and the demo.
- Code and tests: `internal/client/outboxreply.go` (`outboxReply`),
  `internal/ui/outbox.go` (`outboxEvent`, `outItems`);
  `TestN115_ConfirmedCarriesMessageID`, `TestN115_SentRowUntilMessage`.
  The join before a write: `internal/client/joinwrite.go`;
  `TestPostJoinsFirst`, `TestChangeJoinsFirst`, `TestThreadJoinsFirst`. The
  writes that go without one: `TestJoiningWriteStates`,
  `TestEveryChangeJoinStates`, `TestLeftChangeGoesWithoutAJoin`,
  `TestJoinChangeLeftElsewhere`.

### N116. Client-side commands and the server's, in one `/` namespace (§4.1)

§4.1: composer text that starts with `/` is sent as a `command`, which
the server parses; `//` sends a message that starts with `/`. Its last
bullet: "Clients MAY handle a command themselves when it matches a
request, such as `/nick` as `me` or `/join` as `room_join`. They send the
other commands as `command`." A client also has settings of its own to
change from the composer (`/set return lf`, design §8.3, for a phone
user who cannot edit a file mid-session), and an action of its own
(`/add-server`, design §7.1, from M2.3f). Neither matches a request, so
running them locally departs from that bullet, and a server's own `/set
return cr|lf` or `/add-server` can never be reached from this client.

- Question (upstream, clarification needed): may a client keep command
  names for its own settings, and how does a user then reach a server
  command of the same name?
- Interim (M2.3a; widened in M2.3f, 2026-12-09, in M2.4b, 2026-12-11, in M2.4d,
  2026-12-12, and in M2.4g, 2026-12-14): exactly `/set return cr`,
  `/set return lf`, `/add-server <address>` (the sign-in to a server from
  inside the UI, design §7.1), `/read` and `/read all` (marking read on
  purpose, design §4.5), `/reconnect` (what `Ctrl+T` does, design §8.7) and
  `/mouse` (mouse capture off and on, design §8.1; `Ctrl+Y` did too until
  M4.1d1) run locally. `/add-server`, `/read`, `/read all`, `/reconnect` and
  `/mouse` are never sent as a `command`, now or after M3, so a server's own
  `/add-server`, `/read`, `/reconnect` or `/mouse` cannot be reached from the
  input, as for `/upload` (design §8.7); `//add-server`, `//read`,
  `//reconnect` and `//mouse` send a message. Any other line whose first word
  is `/read` says `/read or /read all`, the draft kept; one whose first word is
  `/reconnect` or `/mouse` with words after it says
  `/reconnect takes nothing after it` or `/mouse takes nothing after it`, the
  draft kept. A line whose first word is one of these local commands and that
  has a line break inside says `<name> takes one line` instead, nothing sent
  and the draft kept, as design §8.7 states it (M3.1b1, 2026-12-16). `/read`
  matches nothing the client sends only until M3.x sends
  `activity.read_message_id` (§4.6; `activity` is a notification, not a
  request, so the bullet's "matches a request" applies to it by
  extension): from then it is the bullet's case of a command that
  matches what the client sends, as `/nick` is `me`, and its
  departure ends; decide again then, with N122. Decided by the user,
  2026-12-22 (M3.8a2, brief B15): `/read` and `/read all` stay local
  commands, never sent as a `command`; they send `activity`
  `read_message_id` themselves, which is the case the bullet allows.
  `/keys` (the help) and
  `/quit` (what `Ctrl+C` does) are local too, never sent as a `command`
  (M3.1b2, 2026-12-16), and `/help` is local where the server has no
  `command`, has no session (signed out) or has sent no `server` frame
  yet in this run (agreed by the user, 2026-12-16; with `command` it goes
  to the server, and the client adds
  one local line, `apron-tui keys: /keys (or Esc, then ?)`). Since M3.1b2
  (2026-12-16) any other line that starts with one `/` goes to the
  server as a `command` where `server.capabilities` has `command`, other
  `/set` lines included (only a line whose first two words are `/set
  return` is local), and is never sent as a message where it does not
  (the status bar says `this server has no commands (// sends it as a
  message)`; §4's fallback, design §8.3, §8.7). Since M3.1b3
  (2026-12-16) `/nick` (`me {name}`, §3.3.2) always runs in the client,
  and `/status` (`me {status}`, §4.5.1), `/mute` and `/unmute`
  (`status`, §4.5.3) do too, unless the `server` frame is known to lack
  `status` and the server has `command`: then they go as a `command`.
  These four match requests, the bullet's own case (its example is
  `/nick` as `me`), so they depart from nothing.
  What follows: a server's own `/nick`, and its `/status`, `/mute` and
  `/unmute` where it has `status`, cannot be reached from the input; and
  the argument forms the client takes (`none`; `90`, `30m`, `2h`,
  `1h30m`) are its own, not the server's. Since M3.1c1 (2026-12-17),
  a line that is a strict start of a local command's name (`/set`,
  `/re`, `/m`) opens the completion popup, and Enter puts the local
  name in the draft and sends nothing; the server's command of that
  name is sent by `Esc`, then Enter, or as a line with more words
  (`/set theme dark`). Since M4.1a2 (2026-12-29, brief B6 and B7) this
  has an exception: where the chosen row is a command that takes no
  words, Enter on a start of its name runs it at once, as its name in
  full does. `/keys`, `/prefs`, `/log`, `/mouse`, `/reconnect` and, since
  M4.4a3, `/members` (`/k`, `/p`, `/rec`, `/mem`) send no command, nor does
  `/notify test` (`/not`, since M4.5b); `/read` and `/read all` (`/rea`) send
  `activity`; `/refresh` (`/ref`, since M4.1e1) sends `history`;
  `/unmute` (`/unm`) sends `status`, or goes as a `command`
  where the server lacks `status` and has `command`; `/help` (`/h`) goes
  as a `command` where the server has it, else it is local. Every other
  row, a listed server command's too, is completed as before
  (`TestN116_StartOfNoWordsCommandRuns`). An `/unmute` that is the
  server's own command, its words the server's to define (§4.1), runs at
  once too, as B6 lists it (planner, 2026-12-29). In the command
  line that `/` opens over a draft (M4.1a2), `Esc` ends the line, so the
  server's command of a start is sent there only with more words; and a
  command from that line carries no `reply_to` (§4.1's optional argument;
  B12): one that answers a message is typed in the input after `r`.
  Since M3.1d2 (2026-12-18) `/leave` runs in
  the client as `room_leave` for the room or thread in view (§4.2.2;
  the bullet's own case, its example `/join` as `room_join`) where the
  `server` frame has `rooms` or is not known yet; where it is known to
  lack `rooms`, the line goes as a `command`, or says `<server> has no
  rooms` without `command`. `/leave` with words after it says `/leave
  takes nothing after it` and is never sent (the user's decision, the
  slice's B1): that line matches no request, so this departs from the
  bullet, and a server's own `/leave <words>` cannot be reached from
  the input while the frame has `rooms` (`TestN116_LeaveIsLocal`,
  `TestLeaveTakesNothing`). Since M3.1d3 (2026-12-18) `/join <name>`
  runs in the client as `room_join` for the room of that name or ID
  on the current server, under the same gates (the bullet's own
  example, no departure; `TestN116_JoinIsLocal`). Since M3.2a2 (2026-12-18)
  `/create <title>` and `/create-private <title>` run in the client as
  `room_set` creating a room, under the same gates (no departure;
  `TestN116_CreateIsLocal`). Since M3.2a3 (2026-12-19) `/rename <title>`
  and `/topic [text]` run in the client as `room_set` changing the room
  in view, under the same gates (no departure; `TestN116_RenameTopicLocal`).
  Since M3.2a4 (2026-12-19) `/invite @user` and `/remove @user` run in
  the client as `room_join` and `room_leave` with a `user_id`, under the
  same gates (no departure; `TestN116_InviteRemoveLocal`); `/invite`
  typed in full, then Enter, runs the local command where the server's
  list holds a longer name that starts with it (`/invite-device`),
  and does not complete to it (`TestN116_InviteTypedInFull`). Since
  M3.7a1 (2026-12-21) `/thread <title>` runs in the client as `room_set`
  creating a thread of the room in view, under the same gates (no
  departure; `TestN116_ThreadIsLocal`). Since M3.10b (2026-12-23) `/log`
  runs in the client, opening the server panel, and is never sent, whatever
  the capabilities (no spec request: a server's own `/log` cannot be reached,
  aprond has none; `//log` is a message; `/log` with words after it is
  refused; `/server` stays the server's, D§8.15; `TestN116_LogIsLocal`).
  Since M4.1a1 (2026-12-28) `/prefs` runs in the client, opening the
  Preferences, and is never sent, whatever the capabilities, also where
  the server lists a `/prefs` of its own (no spec request, so a departure
  as `/log` is: a server's own `/prefs` cannot be reached, aprond
  (`3b08304`) has none; `//prefs` is a message; `/prefs` with words after
  it is refused; `TestN116_PrefsIsLocal`).
  Since M4.1e1 (2026-12-29) `/refresh` runs in the client, reading a room
  open to read again (`history`, D§6.4), and is never sent, whatever the
  room, the state and the capabilities (no spec request, so a departure as
  `/log` is: a server's own `/refresh` cannot be reached and is not listed;
  aprond (`3b08304`) has none; `//refresh` is a message; with words after it
  it is refused; `TestN116_RefreshIsLocal`).
  Since M4.5b (2027-01-01) `/notify` runs in the client and is never sent,
  whatever the room, the state and the capabilities: `/notify test` runs the
  test of the banner and the bell, and `/notify` alone or with other words,
  the `/` list closed, says `/notify test` (no spec request, so a departure as
  `/log` is: a server's own `/notify` cannot be reached and is not listed;
  aprond (`3b08304`) has none; `//notify` is a message;
  `TestN116_NotifyIsLocal`).
  `/upload` runs here since
  M4.2a4 (2026-12-29), in every state and whatever the server's
  capabilities: never sent as a `command`, since a local path must not
  reach the server (`TestN116_UploadIsLocal`); a server's own `/upload`
  cannot be reached from the input, and `//upload` sends a message.
  A path that `Tab` completes in it (M4.2a5) is read from this machine
  alone, and nothing of it is sent (`TestN116_CompletedPathStaysLocal`).
  Since M4.2b1 (2026-12-30) a dropped or pasted path attaches its file, and no
  path is put by itself into a command, a draft that starts with one `/`: a
  paste over it opens nothing and is text. Where a file is not attached (one
  refused, one past the 10 a message takes, a no to the question) the path is
  in the text, as a paste always was. Since M4.2b5 (the user, 2027-01-01) a
  line that looks like a path, described next, is ordinary text for attaching:
  files attach over it, and a path put into it stands apart as a word of its
  own, at the end of the text where the cursor is at the line's start or inside
  its first word, so the line stays refused at `Enter`
  (`TestSeveralOverPathLine`, `TestN116_PathLineStaysOneWithCursorInside`). In
  a draft that starts with `//`, a message, a pasted path, or one that `e` puts
  back, with the cursor between the two `/` goes to the end of the text too, so
  that it makes no command of the message. A line that starts with one `/` and
  has another `/` in its first word (a space after a `\` does not end it, as in
  `/My\ Files/shot.png`) is refused, typed or pasted, and stays in the input,
  with any file, for `/upload`'s reason (the user, 2026-12-30;
  `TestN116_PathIsNotACommand`, `TestN116_PathIsNotACommandByAnyRoute`). This
  departs from §4.1, which has clients send a line that starts with `/` as a
  `command`: a server command whose name has a `/` can't be run from the input,
  though the `/` popup lists it. A second `/` before the line sends it as a
  message, and `/photo.png` and `/My Files/a.png` (a plain space) are still
  sent as a `command`.
  Since M4.4a3 (2027-01-01) `/members` runs in the client, opening the
  member list of the room in view, and is never sent, whatever the
  capabilities, also on a server without `rooms` (no spec request, so a
  departure as `/log` is: a server's own `/members` cannot be reached and is
  not listed; `//members` is a message; with words after it it is refused;
  `internal/ui/members.go` (`membersLine`), `TestN116_MembersIsLocal`).
  A `\n` on a one-line command runs it as Enter does (design §8.3). This is for
  lines the user types: a command that comes from a server, as a button of an
  `actions` embed (C.3), never runs a client-side command (`/add-server`,
  `/set return`, `/read`, `/reconnect`, `/refresh`, `/mouse`, `/members`,
  `/upload`, `/notify`). It goes to the
  server as a `command` request, where it reaches the server's own
  command of that name, or as the spec request it matches (`/join`,
  `/leave`, ...), as C.3 says (design §8.7; M2.3f, 2026-12-10). Since
  slice M4.6a an `actions` embed is a card without buttons: its
  `commands` are not read, and nothing is sent
  (`TestOtherCardActionsSendNothing`). So nothing pins the rule on
  buttons until there are some.
  A link's `server=` (A.4) must ask before it adds a server: the client
  neither adds nor connects to a server you have not used because of a
  link, until you say yes to a question that names the server, also for
  a link given to `/add-server` (2026-12-24). No link's `server=` is
  added yet, so no test is named for this: `Enter` in the `o` view only
  copies a link to a server that is not listed (design §9.3), and
  `/add-server`, like every command that takes an address, refuses both
  forms of a link (`TestAddServerWarnings`, `TestNormalizeRejects`).
- Observed: aprond (`3b08304`) accepts a `message` whose text starts with
  `/` (the client turns `//shrug` into `/shrug`) as a message, not a
  command, and a message with a line break as one message with `\n`
  (`handcheck/m2.3a.hc`), 2026-12-08. aprond (`3b08304`) answers a
  `/kick @bob` sent without `body.mentions` with its usage, `Usage: /kick
  @user [<reason>], mentioning exactly one user` (`kickCommand`, read
  from its source; `handcheck/m3.1b2.hc` expects it), 2026-12-16: M3.1b2
  sends no mentions, so a command that names a user waits for the
  mentions slice. (Since 2026-12-27 that scenario sends `/kick bob`,
  which mentions no one: the `@` popup of M3.3a2 completes `@bob` to his
  ID.) M3.3a1 (2026-12-19) sends them: a server command that
  names a member of the room in view as `@<user_id>` carries that
  `user_id` in `mentions` (spec 4.1's `/kick @bob`), so aprond's `/kick
  @carol` removes her where it showed the usage (observed:
  `handcheck/m3.3a1.hc`, aprond at `handcheck.conf`'s commit,
  2026-12-19). A line a local row runs in the client sends none; a line
  a local row hands to the server is a command and carries every token
  (N167).
- Code and tests: `internal/ui/bindings.go` (`commandRow` and each
  row's `run`: which first words are local), `internal/ui/input.go`
  (`command`, `setReturnLine`), `internal/ui/signin.go`
  (`addServerLine`), `internal/ui/markread.go` (`markLine`),
  `internal/ui/connstate.go` (`reconnectLine`), `internal/ui/mouse.go`
  (`mouseLine`); `TestN116_SetReturnAndAddServerAreLocal`,
  `TestAddServerNeverSent`, `TestN116_ReadIsLocal`,
  `TestN116_ReconnectIsLocal`, `TestN116_MouseIsLocal`,
  `TestCommandLineBreakRefused`, `TestN116_OtherSetGoesToServer`,
  `TestCommandHelpWithoutSessionOrFrame`,
  `TestSlashLineGoesToServer`, `TestCommandKeysAndQuit`,
  `TestN116_NotifyIsLocal`, `TestN116_StartOfLocalNameCompletes`
  (`internal/ui/completion.go`, `compKey`); `internal/ui/localcmd.go`
  (`leaveLine`), `TestN116_LeaveIsLocal`, `TestLeaveTakesNothing`;
  `internal/ui/join.go` (`joinLine`), `TestN116_JoinIsLocal`;
  `internal/ui/serverpanel.go` (`logCommandLine`), `TestN116_LogIsLocal`;
  `internal/ui/prefs.go` (`prefsLine`), `TestN116_PrefsIsLocal`;
  `internal/ui/openread.go` (`refreshLine`), `TestN116_RefreshIsLocal`;
  `internal/ui/upload.go` (`uploadLine`), `TestN116_UploadIsLocal`;
  `internal/ui/completion_path.go`, `TestN116_CompletedPathStaysLocal`;
  `internal/ui/input.go` (`looksLikePath`), `TestN116_PathIsNotACommand`,
  `TestN116_PathIsNotACommandByAnyRoute`,
  `TestN116_PathLineStaysOneWithCursorInside`.

### N117. A confirmed post to no room, or to a room gone since (§3.5.1)

§3.5.1 lets a `message` post leave out `room_id` for the server's
default room, and does not say which room that is; the client learns
it only from the record. A room can also be left or deleted while a
post to it waits for its result.

- Question (upstream, clarification needed): may a client learn the
  default room before posting to it (for example from `server`)?
- Interim (M2.3b2, found in its spec review): such a post shows in the
  server's first room while it waits, and once confirmed it gets no
  `sent` row, since no room's view would ever clear it; the message
  shows when its record arrives.
- Code and tests: `internal/ui/outbox.go` (`postRoom`, `outboxEvent`);
  `TestN117_NoSentRowWithoutRoom`.

### N118. A guest sign-in from the UI makes a second guest (§3.2, §3.2.1)

The UI's sign-in runs on a connection of its own and never hands it to
the session (N53, M2.3d2). For a guest without a token, the stored
account holds no credential: the session that starts after the sign-in
signs in as another new guest (§3.2: "The server assigns the
identity"), and the first one is left on the server unused.

- Question (upstream): may a client keep a guest's connection as its
  session, or is there a way to come back as the same guest without a
  token? And may a server leave such unused guests behind?
- Interim (M2.3d2; B12, the user, 2026-12-09): a guest sign-in from the
  UI makes no guest of its own when the guest cannot get a token: on a
  server that offers no token sign-in (N47), the sign-in sends no auth
  and stores the guest scheme, so the session's guest is the account and
  none is left unused. Where token sign-in is offered, the sign-in makes
  the guest as before, and the session signs in with its token: the
  same guest. Only a server that offers token sign-in and still gives a
  guest no token leaves one unused. When no token was stored (the sign-in
  made no guest, or the server gave its guest none), the status bar says
  `signed in as a guest`, with no user_id, and the session's own sign-in
  then names the guest; a guest with a token is stored as a token
  account, and the bar names it. An `/add-server` line (M2.3f) that signs
  in as such a guest on its server's own row is not saved in the input
  history: the guest is named only by the session's sign-in, later, and
  the old user's history is not the guest's. login's guest notice (each later run signs in as a new guest) is
  shown as before. The stand-alone `apron-tui login --guest` is
  unchanged: it has no session to make the guest. It rests on §3.2
  ("guest: no credentials. The server assigns the identity"; a scheme
  not offered is `unsupported`) and §3.2.1. Two consequences go with the
  upstream question: `signed in as a guest` is shown before any auth has
  succeeded, so a server that then denies the session's guest auth shows
  `signed out` right after it; and whether token sign-in is offered is
  read from the `server` frame of the sign-in's connection, not the
  session's (found by the M2.3d2 spec review).
- Code and tests: `internal/signin/signin.go` (`run`, `Env.SessionGuest`),
  `internal/signin/run.go` (`Outcome.Guest`),
  `internal/ui/signin.go` (`signedIn`, `addDone`); `TestN118_UIGuestNotNamed`,
  `TestSignInOutcomeNotes`, `TestN118_UIGuestIsTheSessions`,
  `TestN118_AddServerGuestLineNotSaved`.

### N119. What a `retry_after` wait covers (§1.1, §1.2)

§1.1 lets a server answer a request with `retry_after`, and the client
waits before it tries again. It does not say what the wait covers: that
request only, every request of its method, or everything from the user
(a rate limit is usually per user).

- Question (upstream): after `retry_after` on one request, may the
  client send other requests, of the same method or another, before the
  wait ends?
- Interim (M2.4a2; the user, 2026-12-10): the wait holds the room's own
  page loads only (N65). A page of another room is asked for at once, so
  a user who switches rooms during a wait and scrolls up sends another
  `history` request. If a server limits per user, that request gets its
  own `retry_after`, which the client honors in that room.
- Code and tests: `internal/client/paging.go` (`loadWaiting`, `track.loadUntil`);
  `TestN119_WaitHoldsItsRoomOnly`.

### N120. When the read cursor is held back at rows not loaded (§4.6)

§4.6 lets a client keep a read cursor, and design §4.5 says `R` never
moves across content that is not loaded. Neither says which rows of a
room's view stand for content not loaded after `R`, nor what a room with
no message at `R` does. This is ours: the spec leaves reading to the
client.

- Question (ours): which rows hold `R` back, and when is a room held?
- Interim (M2.4b; the user, 2026-12-11 and 2026-12-12): `R` is held back
  while the room's view has, after the message at `R`, a gap row whose
  range ends after `R`, the older row with `R` below the oldest message
  loaded, or a failure row at C with C at or after `R` (a row at C sits
  after the message at C), and only while the room's newest message is
  above `R`. It follows the view's rows, on screen or not, not the
  client's lower-bound flag. Not held: a discarded row (nothing can be
  loaded), a failure row at the top (no tip), a direct room's no-history
  and memory rows (no row to mark read from), and a room whose `R` is 0 (a
  room joined while running, N96: no message at `R`; drawing its newest
  message reads it, as the web client does). While held, `R` does not
  move at all; once the parts join, it moves as N97 says. The status bar
  says why, and `/read` or the row's menu marks the room read on purpose
  (design §4.5). The older row compares `R` with the oldest message
  item, not the segment's lower end, so it can hold a room with nothing
  missing: N123.
- Code and tests: `internal/ui/unread.go` (`heldBack`, `readCurrent`),
  `internal/ui/statusbar.go` (`heldHint`); `TestN120_HeldBehindGap`,
  `TestN120_HeldBehindOlderRow`, `TestN120_HeldBehindFailure`,
  `TestN120_GapAboveRNotHeld`, `TestN120_DirectRoomNotHeld`,
  `TestN120_MovesOnceJoined`, `TestN120_ScrollingMovesNothing`,
  `TestN120_ZeroRNotHeld`, `TestN120_NotHeldDiscardedOrTopFailure`,
  `TestN120_HeldHint`, `TestHeldHintGolden`. Slice M2.4c: the failure row
  of a room whose history went, the older row at the memory limit, and a
  middle trim's gap hold R by the same rule
  (`TestN120_HeldBehindUntrackedFailure`,
  `TestN120_HeldBehindOlderRowAtLimit`, `TestN120_MiddleTrimGapHolds`).
  Slice M2.4d: the hint waits for the `reconnected` minute to end
  (`TestN120_HeldHintWaitsForReconnected`).
- Slice M3.8a1: a read cursor the server sends (§4.6) is not held: it
  moves `R` past these rows, since you read those messages elsewhere, and
  the hint goes when nothing holds `R` any more
  (`TestServerCursorPassesGap`, `internal/ui`).

### N121. A gap or failure row after the room's newest message (§4.6)

N120's rule (brief B1) holds `R` at "a failure row placed after `R`",
which taken literally includes a row that also lies after the room's
newest message: a failed room whose tip C is its newest message, or a gap
with no message of the room after it (only edits or reactions). `R`
moving to the newest message then crosses nothing that is not loaded,
but the room stayed unread with the hint `unread messages above are not
loaded` until `/read`. The brief's scope and design §4.5 (before M2.4b)
say the row lies "between the message at `R` and the newest". This is
ours: the spec leaves reading to the client.

- Question (ours): does a row after the newest message hold `R`? (a)
  No: only a row before the newest message holds it; (b) yes, as B1
  reads literally, until `/read` or the menu's mark.
- Interim, decided by the user (2026-12-12, brief M2.4b's B13): (a). A
  gap or failure row holds `R` only when it lies before the room's
  newest message: `heldBack` counts gap and failure rows only there; the
  older row is always above it.
- Code and tests: `internal/ui/unread.go` (`heldBack`);
  `TestN121_RowAfterNewestNotHeld`, `TestN121_OlderRowAboveOnlyMessageHeld`.

### N123. The older row holding a room with nothing missing (§4.6)

N120 holds `R` at the older row while `R` is below the oldest message
loaded. `heldBack` compares `R` with the oldest message item, not the
oldest segment's lower end (the older row carries none). A room whose
segment starts right after `R`, or whose message at `R` is not an item
(moved, or folded into a removed-account row), is held though nothing
between `R` and the newest message is missing; the status bar says
messages above are not loaded, until `/read` or the menu's mark. Found by the
M2.4b code and spec reviews (C3, P3). This is ours: the spec leaves reading to
the client.

- Question (ours): (a) accept the false hold: it is conservative, never
  reads across a hole, and `/read` or the menu's mark releases it; (b) give the
  older row the segment's lower end, so `heldBack` holds only when `R`
  is below it; (c) another rule.
- Interim, decided by the user (2026-12-12, brief M2.4b's B13): (a), no
  code change: the older row compares `R` with the oldest loaded
  message, a conservative hold that `/read` or the menu's mark releases.
- Code and tests: `internal/ui/unread.go` (`heldBack`, unchanged);
  `TestN123_OlderRowHoldsWithNothingMissing`.

### N124. A room asked for as private that comes back without `private: true` (§4.2.4)

§4.2.4: when a client asks `room_set` for a private room and the `joined`
record lacks `private: true`, "the client tells the user, and does not use
the room". The room still exists, and the client cannot delete it. Found by
the spec review of the plan PR that gave room management its M3 place.

- Question (upstream): should the client leave the room (`room_leave`), keep
  it hidden, or show it marked as not private? Does the spec mean the server
  may have created a public room the user is now in?
- Interim (M3.2a2, 2026-12-18, the user): the room is not opened and the bar
  warns `#x was created public on <server>; not opened: open it and
  /leave` (the hint reworded in M3.7a1, 2026-12-21, the user: `/leave`
  acts on the room in view). No automatic `room_leave`, and posting in the
  room is not blocked. The check reads the room's row once the create's
  result came, so it runs also when the user edited the draft or moved
  first, and ends with no text on a disconnect, a sign-out, a session that
  ends or another account.
  `/create-private` and, since M3.7a1 (2026-12-21), a `/thread` asked for
  as private (the room or thread in view is private, or any room above it
  that you have joined) are checked;
  `TestN124_PublicRoomNotOpened`, `TestN124_CheckAfterFollowEnds`,
  `TestN124_CheckEnds`, `TestN124_CheckKeepsOtherServersFollow`,
  `TestN124_PublicThreadNotOpened`.
- Not checked (a2's brief, B5; found in its spec review): a result with
  no valid `room_id` (the bar says `created #x`, dim) and a failure whose
  reply was lost (`... it may have been created already: ...`) name no room to
  check. A room such a `/create-private` made shows only by the sidebar's
  lock, or its absence. Kept so, with no text of its own (the user,
  2026-12-18, a question from a2's run).

### N125. The `server` value of a copied link when the address's query holds a secret (§A.4; D§8.13)

A copied link (§A.4) names the server by its address. D§8.13 shows an
address without its query, which may carry a secret, and tokens never go
in URLs. A link without the query may not reach the same server. Found by
the same spec review.

- Question (ours): (a) copy the address without its query, and say so when
  one was dropped; (b) refuse to copy a link for such a server; (c) another
  rule.
- Answer (the user, 2026-12-23; slice M3.10b, brief `docs/briefs/M3.10b.md`,
  B6, B7): (a). A copied link writes the address without its query and its `?`,
  and the bar then says `…, without the address's ?…` in the warning color; the
  query is never shown. A followed link whose `server` has no query and equals
  no listed address means a listed server whose address is the same without its
  query: of several, the server the link's message is on, else the first with
  the room in its sidebar, else the first. A link whose own query differs
  matches none. The short label of a link names the server found this way
  (slice M3.10f).
- Cost: whoever needs the query must get it another way; a server that
  routes by its query alone may be mistaken for another at the same path.
- Code and tests: `internal/ui/apronlink.go` (`writeApron`,
  `apronServerOf`), `internal/ui/copy.go` (`copyApron`);
  `TestN125_LinkLeavesTheQueryOut`, `TestN125_LinkFindsServerWithAQuery`,
  `TestN125_LabelFindsServerWithAQuery`.

### N126. Learning in advance whether `room_join {user_id}` is supported (§4.2.2)

§4.2.2 makes adding someone to a room (`room_join {user_id}`) optional: a
server without it answers `unsupported`. No capability announces it, so a
client can only offer the action and report `unsupported`. Found by the
same spec review.

- Question (upstream, clarification needed): should a capability, or a
  field of the room record, say whether a user may add others?
- Answered in part by `ext:permissions`: where a server lists it,
  `add_members` says whether the user may add others in any room; when it
  is false, clients offer it only in the private rooms the user is in. Not
  used here yet.
- Interim, until answered: offer it with `rooms`, and show `unsupported`
  when the server answers it (D§12 M3, room management).
- The client's half (slice M3.2a1, B3): an add or remove answered with
  `unsupported` ends as the server's error, no failed entry, and is
  never sent again.
- Words (slice M3.2a4, B7; the user, 2026-12-19): `/invite` and `/remove`
  say `<server> cannot add people to rooms: nothing changed` (`… cannot
  remove people from rooms …`), a warning, as a3's ending for
  `/rename` and `/topic`.
- fix-refused-actions-end: these, and `/rename`'s and `/topic`'s, are now
  said in a box, without `: nothing changed`.
- Tests: `TestN126_UnsupportedEndsMemberWrite` (`internal/client`),
  `TestN126_InviteRemoveUnsupported` (`internal/ui`).
- Observed (M3.2a4, 2026-12-19): aprond (`3b08304`) takes `room_join`
  and `room_leave` with a `user_id` and answers an unknown user with an
  error, `Unknown user "nobody"`, not `unsupported`
  (`handcheck/m3.2a4.hc`).

### N127. Order of a new thread's `updated` and its first moved snapshot (§4.2.3, §4.3.1, §4.4, §4.2.1)

§4.2.3 says a new thread's record goes to the parent's members as
`updated`. It gives no order against the snapshots of the messages moved
into it (§4.4), live or in history. §4.3.1 and §4.4 let the parent's
history carry such snapshots (`room_id` the thread, `prev_room_id` the
parent) for a thread whose record the client never got: a thread it is
not joined to is not listed (§4.2.1). A client that takes a room's
watermark from its record (N96) cannot tell, for such a room, what was
there before it first saw it.

- Question (upstream, clarification needed): is a new thread's `updated`
  always sent before the first snapshot moved into it, live and in the
  parent's history? And does a member of the parent always get the
  record of a thread that its history carries snapshots of?
- Interim, until answered (decided by the user, 2026-12-11): a room with
  no watermark takes one at its first counted change, the newest message
  held then (N96); its record, when it comes, takes the mark again. Risk:
  a brand-new message that reaches a thread before any record names it
  reads as read; a non-member gets only moved records through the
  parent. The mark is provisional: the first record that names the room
  (a listing, a `joined`, an `updated`) takes it again from
  `latest_log_id`, once, and moves a direct room's `R` up to it, never
  back, and never a tracked room's. On a server without `rooms` (§3.4:
  core only, no record names a room) there is no mark: a room starts at
  `R` 0 as before the watermark (decided by the user, 2026-12-12).
- Code: `internal/client/unread.go` (`startDirect`, `markRecord`).
- Tests: `TestN127_RoomWithoutRecordTakesWatermarkAtFirstChange`,
  `TestN127_NoRoomsServerStartsAtZero`,
  `TestN127_ProvisionalMarkRetakenOnce`,
  `TestN127_RecordDoesNotMoveReadBackOrTrackedRoom`,
  `TestN127_ProvisionalFlagGoesWithMark`,
  `TestN127_ProvisionalFlagGoesAtAccountChange`,
  `TestN127_ProvisionalThreadThenJoined`,
  `TestN127_ProvisionalThreadThenRelisted`,
  `TestN127_RoomsAppearingEndsNoRoomsFallback`,
  `TestN127_RoomsDisappearingStartsNoRoomsFallback`.

### N128. The divider and your own messages after the saved cursor (design §4.5)

N96 puts the divider, after a restart, at the cursor the last run saved
(when it is below R). A message you posted after that cursor from another
client (apron-web, `apron-tui pipe`) is one you read the room up to, yet
the divider stayed above it.

- Question (ours): where does the divider go then?
- Interim: no earlier than your newest message in the room with an id in
  (saved cursor, R], among the messages the pane holds (unsent posts do
  not count); with none, at the saved cursor as in N96. When the saved
  cursor is not below R, at R. The count, R and the saved cursor do not
  change (the saved cursor still moves only when the newest message is
  drawn), and your messages after the divider still do not show it alone.
  The `divider` line of `reads.log` has `own`: that message's id, 0 for
  none. Not done: live counting (a message from someone else before one
  of yours that came live still counts as unread, and R does not move
  with yours); that waits for read-cursor sync (§4.6 activity).
  A deleted message (its tombstone keeps `from`) and one of yours moved
  into the room (it keeps its message_id and `from`, N36) count as yours,
  as the unread count goes by `from`. Open places the divider again when
  a view brings your message after it placed it (a notice or part of the
  room came first). You are who the pane draws as you, as for divAt.
- Evidence: reads.log of 2026-12-10, room #General on a friend's
  apron-go/11 server: the saved cursor was another user's message of
  Dec 8, R was your message of Dec 10, and the line was `divider
  why:opened div:<saved> r:<R> saved:<saved> unread:0`. The divider showed
  above seven messages, three of them yours.
- Code: `internal/ui/state.go` (`divFor`), `internal/ui/unread.go`
  (`noteDivider`).
- Tests: `TestN128_OwnMessageMovesDivider`,
  `TestN128_OwnMessageMovesDividerBackInView`,
  `TestN128_OwnMessageAfterViewComes`,
  `TestN128_OwnMessageAfterViewMovesSelection`,
  `TestN128_OwnMessageNoCursorOrAtR`, `TestN128_NewestOwnMessageCounts`,
  `TestN128_OwnMessageBounds`, `TestN128_YouFromTheView`,
  `TestN128_SwitchInInputDividerAfterOwnMessage`, `TestReadLogDividerOwn`.

### N129. A message of the view part shown only by an edit in a middle trim's cut (D§4.4, D§4.6; N92)

The store shows a message when its `message_id` or its winning `log_id`
lies in a segment (D§4.4). A middle trim (N92's target, slice M2.4c B7)
keeps every message of the view part, but cuts a range of the coverage.
A message whose `message_id` lies in no remaining segment (below the
oldest one, or in a gap) and whose winning snapshot (an edit) lies in
the cut stays held, and counted in bytes, yet no segment shows it any
more: it hides from the pane until the gap loads again. I1 holds (the
cut claims nothing). Found by the M2.4c spec review.

- Question (ours): (a) accept it as a known limit; (b) narrow the cut to
  start above such a message's winning `log_id` (an edit made late moves
  the cut near the tip, often to nothing, and the interim rule then
  drops the whole view); (c) drop the message too, so that what is held
  matches what shows (the gap's reload brings it back either way).
- Interim (a), the simplest: the code stays as it is. It is met only at
  the top of what is loaded, by an old message edited much later.
- Code: `internal/store/limits.go` (`trimMiddle`).
- Tests: `TestN129_ViewPartShownByLogHidesUntilGapLoads`.

### N130. Reading down through a middle trim's gap until the count limit (D§4.6; N92)

A middle trim (N92's target, slice M2.4c B6–B8) cuts only messages with
`message_id` above the view's `hi`. Scrolling up, what piles up lies above
`hi` and is cut. Reading down through the gap (loaded from above, B10),
what piles up lies below `keep`, and the count path has no trim to `keep`
(the byte budget's step 3 has one). At `RoomMessagesMax` nothing lies
between the two parts, so the interim rule runs: the room is trimmed as
at the bottom, the view goes, and loading older stops. Found by the
M2.4c spec review.

- Question (ours): (a) accept it, as B8 words it ("nothing lies between
  them to cut": the interim rule); (b) trim the segments older than
  `keep` first, as B8 does for the segment cap, and cut again.
- Interim (a), the simplest: the code stays as it is. It needs 50 000
  messages read downward in one room without reaching the bottom.
- Code: `internal/store/limits.go` (`trimMiddle`).
- Tests: `TestN130_ReadingDownThroughGapFallsBackToInterim`.

### N131. A saved cursor below a room's first page: no fill at start (D§6.4 step 7)

The fill for unread counts (step 7) pages back to `R + 1` so that a count
is exact, for a room whose `R` is known when its recovery completes. At a
room's first recovery of the process `R` is not set yet (`settle` runs
after it), and the saved cursor (`Config.Saved`) is not consulted by the
fill, so a saved cursor below the first page gives a lower bound (`Lower`, the
`(n+)` mark) and no older page is requested; a recovery after the first
(a reconnect) pages back to the cursor, and the count becomes exact then.
Found in the fix-closed-app-unread spec and code reviews, 2026-12-13.

- Question (ours): (a) accept it: the first recovery after a start does
  not fill, the count is exact from the next recovery on; (b) give the fill
  the saved start at a first recovery, as it takes `Positions` for `tail`.
- Interim (a), the simplest. Room `e` of `TestN96_SavedReadStartsCount`
  pins the lower bound. Option (b) changes what that test expects: the
  user decides.
- Code: `internal/client/paging.go` (`fillTarget`).
- Tests: `TestN131_SavedCursorBelowFirstPageIsNotFilledAtStart`.

### N133. A notice that comes while its server's panel is open (D§8.13; N89)

B6 of slice M2.4e2 clears a server's notice in the status bar when its
panel opens (`F3`, `/log`, `Tab` / `Shift+Tab`; the key `S` went in slice
M4.1e3). A notice that comes while
the panel is already open on that server is drawn at the log's end, where
the panel follows it, and after `Esc` it shows in the status bar with
`F3 log` for the rest of its minute. Found in the M2.4e2 code and spec
reviews, 2026-12-13.

- Question (ours): (a) keep it: only opening the panel clears the
  notice, as B6 says; (b) a notice that comes while its server's panel is
  open counts as seen and does not take the slot.
- Interim (b), decided by the user, 2026-12-13: a notice that comes
  while its server's panel is open (under whatever is over it) is seen
  there and does not take the status bar's slot; with the panel closed,
  the next one does. Also when the panel is scrolled up, away from the
  log's end where the notice is drawn (found in the re-check): kept, as
  the user worded it.
- Code: `internal/ui/notices.go` (`logNotice`, `panelShows`).
- Tests: `TestN133_NoticeWhilePanelOpenSeen`.

### N134. A first dial that fails, and the welcome in the status bar (B.1; N89)

B3 of slice M2.4e2 shows a welcome in the status bar only on the
server's first connection in the run: its first `Connecting` since start.
When that dial fails (apron-tui started before the network or the server
is up), the welcome of the next connection is the first one the user can
get, and it is logged only. Found in the M2.4e2 code and spec reviews,
2026-12-13.

- Question (ours): (a) keep it: the first `Connecting` is the first
  connection, as B3 says; (b) count a connection only once its server
  frame or a welcome came, so the first welcome of the run reaches the
  bar.
- Interim (b), decided by the user, 2026-12-13: the first connection is
  the first one the server answered on, with its server frame or a
  welcome; a dial that failed before that doesn't count.
- Code: `internal/ui/notices.go` (`noticesState`, `roomlessNotice`,
  `heardOn`), `internal/ui/events.go` (`client.ServerChanged`'s case,
  which calls `heardOn`).
- Tests: `TestN134_FirstAnsweredConnectionShowsWelcome`,
  `TestN134_ServerFrameAnswers`.

### N135. A room-less notice without a sender reads as the client's own text (§3.5; D§9.2; N89)

§3.5 makes `from` required, but B2 of slice M2.4e2 shows a notice without
a `from` (or whose `from.user_id` sanitizes to nothing) as its text alone,
in the log and the status bar. Design §9.2 keeps a prefix of ours on
server text so that it cannot read as one of the client's lines, as
`server error:` does for N93. A non-conforming server can then log
`signed out: token revoked`, which differs from the client's own line
only by its color, and under `NO_COLOR` by nothing. Found in the M2.4e2
spec review, 2026-12-13.

- Question (ours): (a) keep it: only a non-conforming server reaches it,
  and it can only imitate lines about itself; (b) a prefix of ours for a
  notice without a sender, such as `notice: `.
- Interim (a), B2 as written, decided by the user, 2026-12-13.
- Code: `internal/ui/notices.go` (`logNoticeText`).
- Tests: `TestN135_SenderlessNoticeHasNoPrefix`.

### N136. Do a `room_update`'s joined members merge into the kept user objects? (§4.2.1, §4.2.3; D§4.3)

§4.2.3 gives a `room_update`'s `joined` rooms "as in room_list", and
§4.2.1 calls a listing's `members[]` current user objects, which merge
into the kept ones (§3.3.1). Slice M2.4f1's B2 (brief
`docs/briefs/M2.4f1.md`) names a listing's `members[]` as a source and
not a `room_update`'s, and the brief stops on a source B2 does not name.
Found in the M2.4f1 spec review, 2026-12-14.

- Question (ours, for the user): (a) keep B2 as agreed: a `room_update`'s
  joined members change no kept name, and the frame's `users` carry the
  joined rooms' people; (b) merge them too, before the frame's `users`, as
  a listing's are, so a joined room's members can rename a kept user and
  the rooms named after their people.
- Answered (b), merged, decided by the user, 2026-12-14 (on run 2's
  question R1); B2 of the brief names these members as a source.
- Code: `internal/client/names.go` (`noteMembers`),
  `internal/client/live.go` (`liveRoomUpdate`).
- Tests: `TestN136_RoomUpdateMembersMerged`.

### N137. A kept name older than a later message's recorded `from` (§3.3.1, §3.3.3, §4.2.2; D§4.3)

§3.3.1 says to show each field from the kept user object, the recorded one only
as the fallback, and §3.3.3 sends a `user` notification only as a MAY, and only
to connections that share a room with the user. Since slice M2.4f1 (brief
`docs/briefs/M2.4f1.md`) every user is kept until the 50,000 cap (B5) or 32 MiB
of kept users (design §4.6), and a listing no longer drops anyone. A user who
leaves the last room you share and renames reaches you by no current object; his
later messages (posted without joining, §4.2.2, or in a history page) carry the
new name in `from`, and the pane shows the old kept one for the rest of the
session, after a reconnect too. Found in the M2.4f1 spec review, 2026-12-14.

- Question (upstream, and for the user): (a) keep it as is, the spec's
  rule read literally; (b) a kept user absent from a full listing's
  `users` and from every kept member list falls back to the recorded
  `from` (stops being kept, or is marked stale); (c) a membership that
  leaves the last shared room does the same.
- Interim (a): the kept name stays; recorded objects never merge.
  Decided by the user, 2026-12-14 (rare: it needs no shared room).
- Code: `internal/client/users.go` (`keptUsers`),
  `internal/client/names.go` (`noteJoiners`).
- Tests: `TestN137_KeptNameStaysAfterLeaving`.

### N138. A reactor with no kept user object shows as its `user_id` (§3.3.1, §4.7; D§8.6)

§3.3.1 says to show each field from the kept user object, the recorded
one as the fallback, and §4.7 gives a reaction's `from` as a recorded
user object. The store keeps a reaction's `user_id`s only
(`store.Reaction`), so the view overlay's who-reacted line (slice
M2.4f2, brief `docs/briefs/M2.4f2.md`, B5) has no recorded name for a
reactor the kept users do not hold. Found in the M2.4f2 spec review,
2026-12-14.

- Question (ours): show such a reactor by the `user_id`, or keep each
  reaction's recorded `from` name in the store as the fallback?
- Interim: the `user_id`, as B5 decided (the user, 2026-12-14).
- Cost: on a server with opaque `user_id`s the who-reacted line is mostly
  ids for users not kept; and an author who also reacted reads the
  recorded name in the header and the `user_id` under the message.
- What would settle it: the store keeping the recorded reactor's name
  with each reaction (later; not in M2.4f2's scope).
- Code: `internal/ui/viewoverlay.go` (`whoReacted`).
- Tests: `TestN138_ViewReactorNotKeptShowsUserID`.

### N139. Length of room and user ids in the positions files (§2.4)

PROTOCOL §2.4 gives opaque ids no length bound, so a server can make
room or user ids long enough that the positions files (`state.json`,
`tail-<name>.json`) pass the 4 MiB limit a file is read back under
(D§7.7). Found in the fix-positions-file-over-limit spec review,
2026-12-16.

- Question (upstream): should §2.4 bound the length of an id?
- Interim: the files stay within 4 MiB. Past it, a save leaves out, for
  good (from memory too): unknown keys first, then user entries holding
  nothing, then the entries of every user but the live one (the `user_id`
  of the latest sign-in in the process), then the live user's. For each of
  the two: room entries, longest room id first (ties by room id, then user
  id), then `active_room` values, then the user entries these passes leave
  holding nothing. So the live user's entries go last, and with no live
  user every entry is in the first group. If the file still does not fit,
  the save fails and the old file stays (only a huge address can still do
  that). An oversized file reads as discarded, unless its `version` is
  newer.
- At a change of identity, `tail`'s save of the previous user's positions
  already has the new `user_id` as the live one, so it never drops what the new
  one saved in an earlier run. It may drop the previous user's instead, without
  a warning; for the same account (N70) the client then copies the positions it
  holds to the new `user_id`, unless that has positions of its own (N70). In the
  UI this holds for the same account only (`CopyUser` names the new user first).
  Known limit, recorded and not fixed: at a change to another account, a UI
  write before the session's `Reads` still counts the previous user as the live
  one. It needs a file near 4 MiB and the change within the write delay (about 2
  s) of an unsaved read.
- Question (ours; found in the fix-positions-trim-live-user code
  review, 2026-12-22): two accounts in use can share one tail file (the
  stored one and `$APRON_TOKEN` or `--token`, N68). Past the limit, the
  save of one drops the other's rooms first, and `tail` does not say so.
  Decided by the user, 2026-12-22: accepted without a warning, as
  `LeftOut` counts the live user's rooms only; docs/COMMANDS.md says it,
  and that a `--resume=name` for each account avoids it.
- Cost: a lost position costs output from now in `tail` and unread marks
  in the UI, never a wrong resume.
- What would settle it: a bound on id length in §2.4.
- Code: `internal/persist/positions.go` (`Snapshot`, `trim`).
- Tests: `TestN139_PositionsFileStaysWithinLimit`,
  `TestSaveHugeUserIDLosesItsEntry`, `TestSaveEmptiedUsersDoNotFillTheFile`,
  `TestSaveOverLimitDropsLongestActiveRoomsLast`,
  `TestSnapshotLeftOutIsForgotten`,
  `TestSaveOverLimitKeepsLiveUserRooms`,
  `TestSaveHugeDeadUserIDGoesBeforeLiveRooms`,
  `TestN139_TailChangeOfIdentitySaveKeepsNewUser`,
  `TestTailResumeKeepsLiveUserRooms`, `TestSnapshotLeftOutCountsLiveUser`,
  `TestStateKeepsSignedInUserRooms`, `TestStateCopyUserNamesNewUserLive`.

### N140. A thread's `T` before it was opened, and a mark read (§4.2.3; D§6.4 "Threads")

§4.2.3 says messages in a thread cause no `updated`, so a joined thread
that is not open has no signal of news but its room record's
`latest_log_id` and the live records for it. The design (P-m5) compares
that with a saved position `T`, but a thread never opened has no `T` (an
opened thread's `T` is its `C`, saved as it moves), and nothing says what
a mark read does to the mark. Decided with the M3.1a brief, 2026-12-16.

- Question (ours): what is `T` of a thread that was never opened (the
  first run of this build, or a thread joined later), and what clears the
  mark?
- Interim: a thread with no saved `T` takes its newest known position when
  the session first sees it as its `T`, and saves it, so only what comes
  after marks it (B4). A mark read over it (`Mark read past them`, `/read`,
  `/read all`) moves `T` to its newest known position and saves it (B5). Opening
  it clears the mark; an opened thread's `T` then follows its tip as its
  records come, never to a head its recovery has not reached (I3), by a
  mark read neither. A live record that is your own message does not
  count as news: when nothing unseen lies before it, it moves `T` to it,
  so the next listing, whose `latest_log_id` it is, marks nothing; after
  news, a mark read moves `T` past it (found by the code and spec
  reviews, and the re-check of the fixes). The newest known position of
  a thread is the greatest of its room record's `latest_log_id` and the
  `log_id` of a live record for it;
  a thread with neither has no position and no mark (when its first
  position comes, it is taken as `T`). Every live record past `T` marks
  the thread, a reactions record and a membership record (a join or
  leave) too, as the next listing's `latest_log_id` would (§4.2 table:
  it counts every record); only your own messages and reactions are
  skipped. An edit
  or move of your message by another user keeps `from` = you (§4.4), so
  live it is read as yours and marks only through a later listing (the
  known limit). Decided by the user, 2026-12-16. A thread whose log
  started over (N3) forgets `T` when a listing's or a join's
  `latest_log_id` (the log's greatest, §4.2.1) is below it, in the process
  too; an `updated` record's (§4.2.3) keeps `T`; an opened thread's
  restart is found by its recovery. A live reactions
  record carries one element, its acting user (§4.7), so your own
  reaction is skipped like your own message (decided by the user,
  2026-12-16).
- Slice M3.8a1: the server's read cursor (§4.6) at or above the newest
  known position clears the mark too and moves `T` there; below it, as
  with a reaction after the last message you read, the mark stays
  (`TestServerCursorThreads`).
- Cost: after the first run of this build, or for a thread joined while
  the client was closed, news from before the session first saw the thread
  is not marked.
- What would settle it: the web client's rule for a thread's unread mark,
  or the spec naming one.
- Code: `internal/client/threadpos.go` (`syncThreads`, `markThreads`),
  `internal/client/saved.go` (`saveCheckpoint`), `internal/ui/unread.go`
  (`markOnly`).
- Tests: `TestN140_ThreadChangedPastT`, `TestN140_ListingPastT`,
  `TestN140_FirstSeenPositionIsT`, `TestN140_OpeningClearsMark`,
  `TestN140_MarkReadOfThreadClearsMark`, `TestN140_NoMarkWithoutHistory`,
  `TestN140_OwnMessageIsNoNewsAfterListing`, `TestN140_OpeningSavesTAsShown`,
  `TestN140_LogRestartForgetsT`, `TestN140_MarkGoesWithCapability`,
  `TestN140_MarkReadPastOwnMessage`, `TestN140_MarkReadAllClearsThreadMark`,
  `TestN140_LogRestartWhileClosedForgetsT`,
  `TestN140_MarkReadInOpenedThreadSavesTAsShown`,
  `TestN140_LiveReactionMarksThread`, `TestN140_LiveMembershipMarksThread`,
  `TestN140_LogRestartInProcessForgetsT`, `TestN140_UpdatedLowerHeadKeepsT`,
  `TestN140_OwnReactionIsNoNews`, `TestN140_LogRestartKeepsOpenedThreadT`,
  `TestN140_ReactionWithBadFromStillCounts`.

### N141. A write that sets state, resent after `retry_after`: same params, or built again (§1.1, §1.2, §4.7; D§5.4)

N113's interim answer takes a write answered with `retry_after` as not
executed (§1.1 does not say), and D§5.4 sends it again after the wait
"with the same `id`, method, and params". For a write that sets state,
D§5.4 step 3 builds a queued entry "from the current state". After the
wait, a `reactions` request (§4.7: the complete set) built before it may
be stale: another device may have changed my set meanwhile. §1.2 would
allow either: the same `id` with the same params, or a new `id` with
params built again ("changing the params makes a new operation").

- Question (ours): after `retry_after`, is a write that sets state sent
  again unchanged under its `id`, or built again under a new one?
- Interim: the same `id` and params, after the check of D§5.4 steps 1
  and 2 (`internal/client/outboxstep.go`, `stepCheck`, then `stepBuild`,
  which builds once per `id`): one that already holds is done, one
  changed meanwhile fails.
- Cost: a reaction set built before the wait can undo a change another
  device made to my set during it, when the check does not see that
  change (it looks at the one emoji).
- What would settle it: the reactions slice, which can build its check
  to compare the whole set.
- Saves (M3.5a1, found by its code and spec reviews): a save written and
  not confirmed (after a drop, or a `retry_after`) is built again under a
  new `id` when the message has a newer snapshot than the one it was
  built from, since a save replaces every client field (§4.4) and its
  check looks at one field; with no newer snapshot it goes again
  unchanged, as above (`TestSaveStaleParamsRebuilt`).
- Tests: `TestN141_IntentResentUnchangedAfterWait`,
  `TestSaveStaleParamsRebuilt`.

### N142. A server that normalizes a value a write sets, and the "changed meanwhile" test (§1.1, §4.7; D§5.4)

§1.1: "Servers MAY normalize … Clients use what the server sends back."
When the server stores a value other than the one a write sent (a
trimmed title, a fully qualified emoji, §4.7), the recovered record is
newer than the write's base and differs from the intent. D§5.4 step 2
then reports the client's own write, which the server ran, as `changed
meanwhile`.

- Question (upstream): which normalizations may a server apply to the
  values of `message` saves, `reactions`, `room_set` and `me {name}`, so
  that a client can compare its intent with the record?
- Interim: the outbox leaves the comparison to each write's check
  (`internal/client/outbox.go`, `write`); each slice that adds a write
  pins how its check compares (for emoji, without U+FE0F, as §4.7 says).
- Cost: a normalized value reads as `changed meanwhile` until a slice's
  check knows the normalization.
- What would settle it: the spec listing the normalizations, or saying
  that a result carries the stored value.
- `me {name}` (slice M3.1b3, B4; decided by the user, 2026-12-16): the check
  compares the name held for `you` with the name sent, exactly (no trimming, no
  case folding). Equal: the entry is done, nothing sent and nothing said (the
  input says `your name on <server> is already <name>; nothing sent` when it is
  so at typing and no earlier name write waits; while one waits, the line is
  queued behind it and the check decides when its turn comes). Not equal: sent,
  and the name in the result's `you` is shown and kept, whatever form the server
  stored. It never fails as `changed meanwhile`: the newest `/nick` wins, so a
  name another device set meanwhile is overwritten by design. Cost: a name the
  server normalizes (trimmed, say) is sent again each time it is typed, and
  answered with the stored form. A name over 4 092 bytes is sent each time too:
  a name is held cut at 4 096 bytes (design §4.6, N203), so one that long may be
  the start of a longer one (fix-kept-users-byte-cap; `NameHeld`). One
  exception: when its reply is lost and you are signed in again only after the
  resend window (`ResendWindow`, 60 s), it is not sent again, and its entry ends
  as failed (`Expired`, it may have been applied) even when the server applied
  it, since the name held never counts as equal; a shorter name is found held
  then, and the entry is done. A name write dropped at its stall (no answer for
  30 s while the server is heard, fix-stalled-command-no-row) no longer waits,
  and its late result is forgotten: if the server applied it, the name held is
  stale until a `you` comes (a `user` notification, a sign-in, another `/nick`),
  and `/nick` of the old name meanwhile says it is already so and sends nothing
  (kept as the brief's F7; fix-stalled-command-no-row's spec review).
  Observed against apron-go/11 or the demo: not yet (`handcheck/m3.1b3.hc`
  tries `/nick` against aprond).
- Tests: `TestN142_NickComparesExact` (`internal/client`: the check and the
  queued write), `TestN142_NickIsAlreadyYours` (`internal/ui`: the input's
  words), `TestN142_NickNewestWinsOverAWaitingWrite` (`internal/ui`: queued
  behind a waiting name write), `TestN142_NickAfterTheOutboxIsDropped`
  (`internal/ui`: a write the outbox dropped no longer waits),
  `TestN142_NickAfterStallDrop` (`internal/ui`: nor one dropped at its stall),
  `TestN142_NickLongNameIsSent`, `TestN142_NickLongNameAfterALostReply`,
  `TestN142_CutNameNeverHolds` (`internal/client`) and
  `TestN142_NickLongNameIsNeverAlreadyYours` (`internal/ui`): a name over 4 092
  bytes. Emoji pins its with its slice.
- A change of a room, `room_set` with `room_id` (slice M3.2a1, B2): the
  check compares the room's record with the title and description
  given, exactly, an absent one counting as `""`; equal before any
  write of the change ran (never written, or each write answered
  `retry_after`, N113), it is done with nothing sent. It keeps no
  base and never fails as `changed meanwhile`: the newest change wins,
  as `me {name}`'s does, so a title another member set meanwhile is
  overwritten. Cost: a title the server normalizes is sent again each
  time. Test: `TestN142_RoomSetExactNeverChanged` (`internal/client`).
  The input's words (slice M3.2a3, B6, B7; decided by the user,
  2026-12-19): `/rename` and `/topic` compare what is typed with the
  title or description the client holds for the room, exactly; equal says
  `#ops already has that name; nothing sent` (`already has that topic`,
  `already has no topic`), dim, nothing queued, the line saved; while an
  earlier change of the same field of the same room waits, the line is
  queued behind it and the client's check decides when its turn comes (a
  change that ends with `Holds` says the same words). Test:
  `TestN142_RenameAlreadyHeld` (`internal/ui`).
  The input checks only while the server is live and its room list
  came on this connection, the records the client's own check
  (`roomSetWrite.check`) trusts; offline, or after a reconnect before
  the room list, the line is queued and that check decides, so a title
  is compared only on a record current on this connection (a
  `room_update` still on its way can still be missed) (found by the
  M3.2a3 spec review; decided by the user, 2026-12-19). Test:
  `TestN142_RenameQueuedWhenNotListed` (`internal/ui`).
- A save's edit (slice M3.5a1, B3): step 1 compares the text, and the
  mentions when the edit sets them, exactly. A newer snapshot with the
  edit's own text is never `changed meanwhile`, even when its mentions
  differ (the server may rewrite them): the edit is sent again. Test:
  `TestN142_EditMentionsNormalizedNotChanged` (`internal/client`).

### N143. A write that sets state in a room whose recovery failed (§1.2; D§5.4)

D§5.4 checks a write that sets state against the current state "after
the room's recovery", and lets a room whose recovery failed hold no
posts. When recovery fails, the store holds the room as it was before
the drop: a check against it cannot see a change made meanwhile, and
could send the write again over another device's change.

- Question (ours): in a room whose recovery failed, does a write that
  sets state wait, fail, or go on the state the client has?
- Interim: it waits, and holds its room's queue (posts behind it too),
  until a later recovery of the room completes: at the next reconnect,
  or on the same connection after a room record, the room's Retry, or
  the end of a long `retry_after` wait
  (`internal/client/outboxstep.go`, `stepHold`). Unconfirmed and past
  its 60 s by then, it fails as expired unless its check finds it done
  or changed (N4). Its row stays as it was meanwhile.
- Cost: a post behind it waits as long; nothing tells the user why. A
  room failed as too large recovers only by its Retry, also across
  reconnects; until then, `d` on the row is the way out.
- Decided by the user, 2026-12-16: it waits, as above (not failed, not
  sent unchecked). The first slice whose write sets state makes its row
  say why it waits.
- What would settle it: the spec saying what a client may assume of a
  room it could not recover.
- Join and leave (slice M3.1d1): `room_join` and `room_leave` are not held
  (decided by the user, 2026-12-17, after the reviews): their check reads
  only the sidebar's rows, which this connection's listing refreshed, not
  the room's history, so the reason above does not apply to them. They are
  written on a failed recovery, in their room's queue; on a connection live
  without a listing (N62) they are sent unchecked as before.
- The room writes (slice M3.2a1, B4): a change of a room (`room_set`)
  and an add or remove (`room_join` and `room_leave` with `user_id`) are
  not held either. A change's check reads only the room's record, and
  only for a joined room on a listed connection, whose record the
  listing and `updated` keep current (§4.2.1, §4.2.3); any other room's
  change is sent unchecked. An add or remove reads nothing. A create is
  a creating write, never checked. Every other write that sets state
  keeps the hold.
- A save on a connection without `edit` (slice M3.5a1, B6) fails
  `NoEdit` unless step 1 finds it done; when the recovery of its queue's
  room, or of another room it waits for (the next item), failed, step 1 is
  not looked for, and it fails.
- A save whose message was moved to another room
  (fix-moved-save-room-check) waits for that room's recovery as for its
  queue's, and is held the same way when it failed (decided by the user,
  2026-12-23): an edit made after the move is only in that room's log
  (§4.3.1). The posts behind it in its queue wait as long. A move or a
  delete that the snapshot held shows applied is done without that wait.
  The Retry that ends such a wait (Cost) is then that other room's.
- Tests: `TestN143_IntentWaitsOnFailedRecovery`,
  `TestN143_WaitPastWindowExpires`, `TestN143_JoinLeaveSentOnFailedRecovery`,
  `TestN143_RoomWritesSentOnFailedRecovery`,
  `TestN143_SaveWithoutEditNotDoneOnFailedRecovery`,
  `TestN143_MovedSaveWaitsOnFailedRecovery`,
  `TestN143_MovedSaveGoesOnAfterRetry`,
  `TestN143_WaitWithOwnRoomFailedExpires`,
  `TestN143_MovedSaveWithoutEditNotDone`,
  `TestN143_StalledSaveWaitExpires`,
  `TestN143_ActionWaitsOnFailedRecovery`.
- fix-refused-actions-end: the wait is as above. What fails at its turn
  otherwise and did not run (a delete or move on a server without `edit`, a
  reaction without `reactions`) now ends with a box, with no row and nothing
  held; an edit keeps its row and holds nothing.

### N144. Line breaks in a `command`'s `body.text` (§4.1)

§4.1: `body.text` "is the command line as the user typed it, slash
included. The server parses it." The spec does not say whether the line
may hold a line break, or what the server makes of one. A composer
keeps line breaks (a draft of several lines), and a command such as
`/server description <text>` may want several lines.

- Question (upstream, clarification needed): may a command line contain
  line breaks, and does the server read them as whitespace or as part of
  an argument?
- Interim (M3.1b2, the user, 2026-12-16): a `command` keeps its line
  breaks: `body.text` is the line as typed, less the spaces and line
  breaks at its end. A local command stays one line (`<name> takes one
  line`, M3.1b1), so this is for the lines the server runs.
- Observed: apron-server-go `3b08304` reads the command line by its
  source (`commands.Parse` and `Cut`): the text is trimmed, the name
  ends at the first whitespace of any kind, a line break too, and the
  arguments are the rest, trimmed, with their line breaks. Read from the
  code, 2026-12-16; `handcheck/m3.1b2.hc` runs commands against aprond,
  and a line break by hand is on the PR's list.
- Cost: a server that reads a line break as the end of the command
  would run the first line only; nothing tells the user.
- What would settle it: the spec saying what a command line may hold.
- Code and tests: `internal/ui/input.go` (`command`, `serverCommand`);
  `TestN144_CommandKeepsLineBreaks`.

### N145. The link from a `~private` notice to the command it answers (§4.1, A.1)

§4.1's examples send the server's answer to a command as a `~private`
notice in the room, and then the command's result. Nothing in the notice
names the request it answers, so a client cannot tell which notice
belongs to which command when two run at once.

- Question (upstream, clarification needed): may a client link a
  `~private` notice to a command, and by what?
- Interim (M3.1b4, B5-B7, replacing M3.1b2's "no link", B16): a
  `~private` notice is linked to a command when it comes while that
  command is written on the connection and has no result yet (its outbox
  entry is `Sending`), and its `room_id` is the command's, or both have
  none. A notice that comes while the command is queued, after its
  result, or while the room's written entry is a post, or from another
  sender, is not linked. A linked notice still shows in its room as
  other notices do, never stored; in the server's log it shows under the
  command's line (its first 3 lines and a count of the rest); one with no
  room is no entry of its own. Code: `linkAnswer` (notices.go).
- Cost: it rests on the queue writing one entry per room at a time and
  waiting for its result (D§5.4, "Order"), and on the server sending the
  answer before the result, in the command's room. A server that sends
  the notice after the result, or with another `room_id`, loses the
  link: the notice is then a notice as before. Two commands of
  different rooms written together are told apart by the room only.
  Neither §4.1 nor A.1 gives the notice the request's id or an order,
  and A.1 sends `~private` notices for other things too (welcomes,
  errors, reminders): any `~private` notice of the same room, or with
  no room, that comes while the command is written is taken as its
  answer. A roomless one is then no log entry of its own, only lines
  under the command's (3 and a count), and it is in no log until the
  command ends; a command that stays written takes every roomless
  `~private` notice until it ends, at the latest at 30 s with no answer
  once the server has been heard since its write, when it is dropped
  (fix-stalled-command-no-row; with nothing heard since its write it
  ends with the connection, and is sent again after the reconnect when
  that comes within 60 s of the write, N4, and fails otherwise; a link
  that dies silently after one frame heard since the write still drops
  it at 30 s).
  With the server panel open such a notice shows nowhere until then
  (N133). The user kept B7 as agreed (2026-12-17): the link holds
  until the entry ends (a stalled one is dropped at 30 s once the server
  was heard since its write, 2026-12-20:
  a later notice is one of its own), and a roomless answer keeps 3 lines
  and a count, with no entry of its own. A roomless command dropped at
  its stall frees the roomless queue while its answer may still come:
  from the drop until the next roomless command ends, no roomless notice
  is linked to a command, so the next command's own answer is then an
  entry of its own (fix-stalled-command-no-row's code review; Code:
  `roomlessHeld`). Interim, from that branch's re-check (2026-12-20):
  "ends" means the server's answer to it, a result or an error, which
  comes after the answers of the commands written before it; one ended
  never written (the client's own "no commands" error) leaves the hold
  as it is.
  A command with a room that `d` or `e` ends sets a hold on its room in
  the same way (brief `docs/briefs/fix-late-command-answer.md`; Code:
  `roomHeld`). One rule for both (the user, 2026-12-23): the end of a
  command sets a hold when a write of it on the current connection has
  no answer yet, in whatever state it is (`OutboxEntry.OpenWrite`,
  `TestN145_OpenWrite`): sending, or queued or failed by a `retry_after`
  that answered one of two writes (a retry of a stalled one). A reply of no
  known shape is no answer. One never written, one whose every write was
  answered, and one written only on an earlier connection (unconfirmed,
  expired) set none and leave one that is on
  (`TestN145_NoHoldWithoutAWrite`, `TestN145_HoldKeptAfterFailure`,
  `TestN145_NoHoldAfterServerAnswer`).
  A hold ends when the server answers, with a result or an error, a
  command of that room (or with no room) sent after it, or when the
  connection ends, or at a sign-in with a new session, the outbox taken
  over or not: by A.1 a `~private` notice goes to "only this connection"
  (`TestN145_ConnectionEndEndsHold`, `TestN145_NoHoldAfterATakeover`).
  §4.1, normative, says only that the server sends `~private` to the sender.
  A.1 is informative; protocol/HISTORY.md's v7 "Changed" backs it: servers
  send such a notice "only to the connection it is for, not to every
  connection of the user". The cost: a server that sends it to all the
  sender's connections can still get a late answer linked to the next
  command after a reconnect, as before this fix. A `retry_after` to the next
  command,
  or a reply of no known shape, ends none
  (`TestN145_HoldKeptByRetryAfter`), nor does the end of an older
  command, or of one never written.
  While a room is held the next command's own answer is not under its
  line either: it is a notice in the room, or an entry of its own in the
  log when the room is not in the sidebar. And the next one's result ends
  the hold even when the late answer has not come: that one is linked if
  a third command is written then, a case left open
  (`TestN145_NoLinkToNextAfterDiscard`, `TestN145_DiscardHoldKept`).
  Two more cases are left open, where the late answer still goes under the
  room's next command. One: a command written, then ended by the client's
  own "no commands" error (N146), when the server takes `command` away and
  gives it back on one connection. The other: a command written twice whose
  one write the server ends (a final error or a result) while the other's
  notice comes later: it ended by itself, so no hold is set.
- What would settle it: the spec giving the notice the request's `id`,
  or saying the notice comes only between the request and its result.
- Observed: aprond sends `/help`'s notice before its result, in the
  command's room (its source, read 2026-12-17); the live check is
  `handcheck/m3.1b4.hc`.

### N146. A `command` to a connection without the capability (§4, §4.1)

§4 says a client without a capability "uses the fallback: no commands".
The fixture `wire/session/request-errors.json` has the client write
`command` to a server without the capability and take its `-32601
Unsupported method` as the rejection (wire README, operations).

- Question (upstream): may a client write a capability's request to a
  server that lacks it, as the fixture does, or never?
- Interim (M3.1b2, B7, B8): never. A line typed where the server is known
  to lack `command` is not sent; one queued earlier, whose connection
  lacks it when it would be written, ends as the client's own error,
  `this server has no commands`, on its echo. One written before, on a
  connection that dropped with no answer, may have run: it fails as a
  row that says so, or with no room in the status bar (found by the
  M3.1b2 reviews). A retry of that row, while the server still lacks it,
  ends it as the error on its echo. A stalled one, still unanswered on
  a connection whose later `server` frame dropped `command`, is not
  written again by a retry: it fails the same way, and no longer shows as
  stalled or without a reply (found by the second code review and its
  re-check). That first write is still pending on the live connection:
  a second retry writes nothing and leaves the row failed (it may have
  run), and a late result, or error, of that write resolves the command
  as done, with its error on the echo (B6) (found by the re-check of the
  fixes). Agreed by the user, 2026-12-16.
- Join and leave (slice M3.1d1; found by its code and spec reviews):
  `room_join` and `room_leave` need `rooms` (§4) and go the same way.
  Never written, one ends as a `MembershipDone` with the client's own
  error, `this server has no rooms to join or leave`; one written before
  fails as `NoRoomsCapability`, which may have run, and a retry and a late
  answer work as for a command.
- The UI (slice M3.1d2): a `/leave` queued before the frame and ended
  that way says `could not leave #ops: this server has no rooms to join
  or leave` (`TestLeaveEnd`); one failed as `NoRoomsCapability` says
  `/leave #ops failed: this server has no rooms now; it may have left
  already; it is in the input history`, as a command's `NoCommands`
  (found by the second code review; the text agreed by the user, 2026-12-18,
  `TestLeaveFailedWithoutRooms`).
- Cost: none against a server; the fixture's command step runs in a
  changed form (`TestRequestErrorsSends` drops its request and reply).
- What would settle it: the fixture or the spec naming one.
- Code and tests: `internal/client/outboxstep.go` (`stepCapability`,
  `stepRewrite`, and each write's `capability`),
  `internal/ui/input.go` (`serverCommand`);
  `TestN146_CommandNeverWrittenWithoutCapability`,
  `TestN146_CommandWrittenThenCapabilityGone`,
  `TestN146_CommandWithoutRoomCapabilityGone`,
  `TestN146_StalledCommandRetryAfterCapabilityGone`,
  `TestN146_StalledCommandSecondRetryKeepsPendingCall`,
  `TestRequestErrorsSends`, `TestN146_JoinLeaveNeverWrittenWithoutRooms`,
  `TestN146_JoinWrittenThenRoomsGone`,
  `TestN146_StalledLeaveRetryAfterRoomsGone`,
  `TestN146_StalledLeaveSecondRetryKeepsPendingCall`,
  `TestN146_JoinLateErrorAfterSecondRetryBeforeStep` (R gives a join or
  leave a new id; the first write's late error still ends it),
  `TestN146_CommandLateErrorUnderReplacedIDIgnored` (a command's old id
  is another user's: its late error is ignored),
  `TestN146_JoinLateErrorUnderReplacedIDIgnored` (R gives a join or leave
  a new id also as another user; the pending call is then the old user's,
  and its late error does not end the new user's entry; a same-user
  retry keeps the call pending, as above).
- M3.2a1 (B5, the user, 2026-12-18): `room_set`, and `room_join` and
  `room_leave` with a `user_id`, are written to a connection with `rooms`
  only, as a join of yourself is: queued before the frame on one without,
  each ends with `this server has no rooms to join or leave`, never
  written and never sent as a `command`
  (`TestN146_RoomWritesNeedRooms`); written before on a connection that
  dropped, it fails as `NoRoomsCapability`
  (`TestN146_RoomSetWrittenThenRoomsGone`). The words a2 to a4 show are
  theirs.
- M3.2a2 (B5, B7, the user, 2026-12-18): a create queued before a frame
  without `rooms` says `could not create #x: <server> has no rooms`, a
  warning, never the client's raw text; the UI reads the client's own
  error by code 0 and the text of `client.ErrNoRooms`, as a server's
  error always has a code (`TestN146_CreateNoRooms`). One written before
  fails as `/create #x failed: this server has no rooms now; it may have
  been created already; it is in the input history` (`TestCreateEndTexts`).
- M3.2a4 (B5, B10, the user, 2026-12-19): an add or remove queued before
  a frame without `rooms` says `could not add carol to #ops: <server>
  has no rooms` (`could not remove carol from #ops: …`), a warning
  (`TestInviteRemoveDone`); one written before fails as `/invite @carol
  failed: this server has no rooms now; it may have been added already;
  it is in the input history` (`/remove`: `removed already`;
  `TestInviteRemoveFailed`).
- M3.5a1 (B6, the user, 2026-12-20): a save (edit, delete, move) is
  never written to a connection without `edit`. It fails as `NoEdit`,
  queued or written before (`MayBePosted` when a write may have run),
  never ended as the client's own error, unless step 1 finds it done
  (`TestSaveNeedsEdit`).
- A message with a file (slice M4.2a2) is never written to a connection
  without `embed:upload`: it fails as `NoUploads` and stays in the outbox
  with its text, also when never written, and is marked as maybe posted
  where a write of it, under any `id`, got no answer and may have run
  (`TestN146_UploadWithoutCapability`). Its row says `failed: this server
  doesn't take files now`, with `it may have been posted already` where it
  may have (slice M4.2a4, `TestUploadFailWords`); `/upload` itself says
  `this server doesn't take files` before the file is opened.
- fix-refused-actions-end: where the text above says a save or a reaction
  without its capability fails and stays, that is now an edit (its row,
  holding nothing) or a write that may have run; a move, deletion or reaction
  that did not run ends with a box that gives the words. A refused add,
  remove, create or change is a box too; the client's own errors stay in the
  status bar.


### N147. A `#` reference after a letter that is not ASCII (A.3)

A.3: a `#` reference's "prefix is not preceded by a letter or digit".
It does not say whether a letter is an ASCII one or any Unicode letter.
A.3's ID characters are ASCII (`[A-Za-z0-9_.+@:-]`), so `é#ops` is a
reference under the first reading and not under the second.

- Question (upstream, clarification needed): which letters and digits
  stop a `#` (and an `@`) reference?
- Interim (M3.1c2, B1, the user, 2026-12-17; recorded at the reviews,
  the user's OK on it 2026-12-17): ASCII letters and digits only, and a
  `#` before stops it too. `é#o` opens the completion popup, `tag#ops`
  and `2#ops` do not.
- Cost: a client that reads "letter" as Unicode would not take `é#ops`
  as a reference; the text still sends as typed, so only what is shown
  differs: the popup, and in a message's text a room of the sidebar or a
  known one (M3.10d), drawn here in cyan with its title (M3.10b) and there
  as plain text.
- What would settle it: A.3 naming the character class.
- Mentions (M3.3a1, 2026-12-19): the same reading for an `@` before a
  mention token: only an ASCII letter or digit before it stops it, so
  `é@bob` gives `bob`.
- Text (M3.10b, 2026-12-23): the same for a `#room_id` drawn in a message
  with its room's title: `é#ops` is one, `tag#ops` is not. Unlike the
  completion popup, a `#` before it does not stop it (`##ops` draws `#ops`,
  as the `@` rule reads `@@bob`).
  Where a mention or a role lies inside the run (a room `ops.@bob`), that
  is drawn and the room is not (docs/briefs/M3.10b.md, B12). The same for
  a look-alike `@id`, so that its `[≈]` is never hidden (the user,
  2026-12-23) (`TestRoomTokenWithAMentionInside`).
- Code and tests: `internal/ui/completion.go` (`roomWord`,
  `asciiAlnum`), `internal/ui/mention.go` (`scanTokens`);
  `TestN147_HashAfterNonASCIILetterOpens`,
  `TestN147_AtAfterNonASCIILetterIsMention`,
  `TestN147_AtPopupAfterNonASCIILetter` (the `@` popup, M3.3a2);
  `internal/render/tokens.go` (`scanSigil`),
  `TestN147_HashInTextAfterNonASCIILetter` (M3.10b).

### N148. A legal `room_id` with no `#` form (§2.4, A.3)

§2.4 makes a `room_id` any string without white space or controls. A.3
can reference only an ID that is one run of `[A-Za-z0-9_.+@:-]`
starting and ending with a letter, a digit or `_`. A legal ID such as
`ops.` or `a/b` therefore has no `#` form, and the spec gives no escape.

- Question (upstream, clarification needed): should A.3 have a form for
  every legal `room_id`, or §2.4 limit the IDs a server makes?
- Interim (M3.1c2, B5, the user, 2026-12-17): the completion popup lists
  such a room marked `[≈]`; `Enter` on it inserts nothing and the status
  bar says `this room's ID cannot be written as #id; not inserted`.
- Cost: such a room cannot be referenced from message text.
- What would settle it: the spec giving the form, or limiting the IDs.
- Widened to `user_id` (M3.3a1, the user's OK, 2026-12-19): §2.4's
  `user_id` can hold characters outside A.3's set too, so such a user has
  no `@` form and can't be typed as a mention; the input never sends it.
  And in `@alice+@bob` the A.3 run is `alice+@bob`, so the inner `@bob` is
  not a token (no member of that ID, nothing sent).
- Code and tests: `internal/ui/completion.go` (`wholeID`, `compNotAnID`),
  `internal/ui/mention.go`; `TestN148_IDWithNoHashFormNotInserted`,
  `TestCompletionRoomsUnsafe`, `TestN148_UserIDWithNoAtFormNotMentioned`,
  `TestN148_RunSwallowsInnerAt`, `TestN148_UserIDWithNoAtFormNotInserted`
  (the `@` popup, M3.3a2: `this user's ID cannot be written as @id; not
  inserted`), `TestCompletionPeopleTokenStart` (the `@` popup opens only
  at an `@` that starts a token: `@alice+@bo` opens nothing on the inner
  `@`, and `@bob@ho` completes `bob@host`).

### N149. A command list kept for one `user_id` (ext:command_list)

`ext_command_list.md` says "Clients keep a result for one `user_id`
only" (§3.3.3), and that a server that advertises `ext:command_list`
also advertises `command`. It does not say when a client asks again, or
what a connection that comes back as the same user does with the list.

- Question (upstream, clarification needed): does a list outlive the
  connection it was asked on, for the same `user_id`; is it stale after
  a role change (§3.3.4) or a room created on the same connection; and
  may a client ask for a server that lists `ext:command_list` without
  `command`?
- Interim (M3.1c4, B7, B8, the user, 2026-12-17): the list is kept
  across a reconnect with the same `user_id` and shown until the new
  connection's first `/` word asks again, which shows no `asking` row;
  the answer replaces it, and a failure keeps it. It is dropped on a
  `user_id` other than the one it was given for (a guest without a token
  is new on every connection), on sign-out, and on a server frame that
  lists no `ext:command_list` or no `command`. A frame with
  `ext:command_list` and without `command` is never asked.
- Cost: a command the server added or withdrew between two connections
  of the same user shows until the next answer. Within one connection,
  as the same `user_id`, the list can also go stale: after a role change
  (§3.3.4) or a room the user creates (aprond lists `kick` only to a
  room's creator or a moderator), such a command has no row until the
  next connection. It still goes to the server when typed (a line not in
  the list is sent as a command, the extension's third rule).
- What would settle it: the extension saying when a result is stale.
- Code and tests: `internal/ui/completion_server.go` (`cmdList`);
  `internal/client/commandlist.go`; `TestN149_KeptForOneUserID`,
  `TestCompletionServerDropped`.

### N150. A live joiner's name is kept (N85) against `membership.json` step 27 (§3.3.1, §4.2.3)

The wire README says a recorded object never merges into the kept users.
`membership.json` step 27 expects no kept user for carol, who joined by a
live `room_update` membership. The session keeps the name such a membership
gives (N85, slice M2.4f1 B4: a member who left, renamed while no room was
shared, and joined again shows the new name; a room named after its people
needs it).

- Question for the spec's authors (clarification needed; the user raises
  it): is a client to keep the name of a joining member, as the web client
  does, or never merge it, as the fixture says?
- Interim (the user, 2026-12-17: M3.1d1, B6): keep N85's behavior. The
  fixture runner leaves the `users` state of `membership.json` out
  (`fixtureIgnored`, `internal/client/fixture_test.go`); the rest of the
  fixture runs.
- Cost: the runner checks one state less of this fixture; `users.json`
  (M3) needs the same state.
- What would settle it: the spec or the fixture saying which.
- Code and tests: `internal/client/names.go` (`noteJoiners`);
  `TestN150_JoinerNameKept`.

### N151. What aprond answers to a join of an unknown room, to the listing of rooms not joined, and to `room_set` and the adds and removes (§4.2.1, §4.2.2, §4.2.4)

Observed, not a question: the spec has no `not_found` code (§1.1), and
does not say how a server answers `room_join` of a room it does not show.

- Observed (M3.1d1, 2026-12-17): aprond (apron-server-go `b9ca7aa`, 13
  commits after the hand-check pin `3b08304`; the pin not run) answers
  `room_join` of an unknown room with
  `invalid_params` and the message `Unknown room "x"`, and
  `room_list {filter:"not_joined", members:true}` with the rooms in its
  own order, each with `members`. The demo was not observed.
- The session keeps the order the server gives and ends a join with the
  server's error, whatever its code.
- Observed (M3.2a1, 2026-12-18, the same checkout): `room_set` without
  `room_id` makes a room, and with `private: true` a private one, whose
  row has `private`; with `room_id` and a title and description it
  changes the record, and `description: ""` takes the key out of the
  record a member is sent. `room_join` with a `user_id` adds that user
  to a room the sender created (the added user is sent the room, with
  its description). `room_leave` with the creator's `user_id`, by
  another member, ends with `denied` and `Only the creator of <title>
  or a moderator can remove people from it`. From its source
  (`aprond/rooms.go`), not run: `denied` when adding to a room you have
  not joined, `too_large` for a title or description over its limits,
  `denied` past its limit of private rooms (a thread made without
  `private` takes its parent's). The session sends each as asked and
  ends the write with the server's error, whatever its code.
- Observed (M3.7a3, 2026-12-21, the same checkout): `room_list
  {parent_room_id, filter:"not_joined", members:true}` names a public
  thread of the room that the user is not in, with its
  `parent_room_id`, and no top-level room.
- Tests: `TestIntegrationJoinLeave`, `TestIntegrationRoomWrites`
  (`-tags integration`).

### N152. A gap row asked from below at the memory limit loads from above (ours)

Not a spec question: the protocol has no memory limit. Design choice
(the user, 2026-12-18; found by the M2.4c reviews).

- A gap row asked from below loads an older page of the segment under it
  (`LoadOlder`). At the memory limit (`store.CanLoadOlder` false: the room
  holds `RoomMessagesMax`, or Evict trimmed it in view) older pages are
  refused, so the row's `Enter to load` did nothing.
- Interim (decided by the user): at the limit, `LoadGap` from below
  loads from above, the same forward request as `FromAbove`, so the page
  lands above the row. Newer loads stay open at the limit (D§4.6, M2.4c
  B5 stop only older ones), and no trim drops the page just loaded so
  that the same page is asked again: `trimMiddle` cuts only above the
  view's `hi`, and the trims to the newest (`trimNewest`, N130, and the
  byte budget's `trimTo`) take the gap row with what they drop of the
  page. A load held over a wait or a reconnect stays forward.
- An older page of a gap asked before the limit arrives (the user,
  2026-12-26): not sent yet, held or in a short wait, it goes from above
  when it is sent, as a new request; in flight, its page is applied, on top
  of what came live meanwhile (the middle trim waits for the load, N92),
  and the trims run after it. A page that arrives
  while the room recovers is not applied, as ever, and the load goes from
  above. A limit that lifts before the send changes nothing.
- The load ahead (M2.4a3 B5, B6) would then page a whole gap it reached
  from below: each page lands above the row, so the row stays in range
  and keep-up asks again until the segments merge, though the row was
  never selected (F6). Interim (decided by the user, 2026-12-18): at the
  limit the load ahead asks such a row, while it is not selected, for one
  page per move (asked again only if the session dropped the ask); once
  that page has landed keep-up does not ask again by itself, a later
  move asks once more, and Enter or a move onto the row keeps paging it.
- Tests: `TestN152_GapFromBelowAtLimitLoadsNewer`,
  `TestN152_GapFromBelowAfterViewTrimLoadsNewer`,
  `TestN152_GapFromAboveAtLimitTrimsToNewest`,
  `TestN152_HeldGapLoadAtLimitStaysForward`,
  `TestN152_HeldGapLoadAtLimitOverReconnect`,
  `TestN152_GapRowFromBelowAtLimitAsks`,
  `TestN152_GapShrunkFromAboveHoldsR`,
  `TestN152_LoadAheadFromBelowAtLimitAsksOnce`,
  `TestN152_LoadAheadFromBelowAtLimitDroppedAsk`,
  `TestN152_LoadAheadFromAboveAtLimitKeepsUp`,
  `TestN152_LoadAheadFromBelowAtLimitTap`,
  `TestN152_GapLoadLimitDuringReconnect`,
  `TestN152_GapLoadLimitDuringShortWait`,
  `TestN152_GapLoadLimitDuringLongWait`,
  `TestN152_GapLoadLimitDuringReply`,
  `TestN152_GapPageAtLimitShrinksGap`,
  `TestN152_GapPageWhileRecovering`,
  `TestN152_GapLoadLimitLifts`,
  `TestN152_OlderRowLimitStops`,
  `TestN152_FillPageLimitStops`,
  `TestN152_GapLoadLimitWaitEndsNotLive`,
  `TestN152_GapGoneAtLimitDropped`.

### N153. A `not_joined` listing can't say it is partial, and rooms can't be looked up by title (§4.2.1)

Clarification needed (upstream).

- Spec: `room_list` with `filter: "not_joined"` answers with rooms, and
  §4.2.1 lets the server leave some out; the answer has no field that
  says it is partial. A client that asks for a room by name can't tell a
  room that does not exist from one the server left out. The apron-tui
  snapshot keeps at most 500 rooms and counts the rest (`More`), so it
  has the same gap on its side. There is no request that finds a room
  by its title.
- Interim answer (M3.1d3, B14, decided by the user, 2026-12-18): keep
  `no room #x on <server>` for a name the listing lacks, even when
  `More` is above 0; a valid `room_id` is still queued as typed, and the
  README says a room the listing lacks, a thread not joined among them,
  is joined by its ID.
- A room's threads (M3.7a3) are taken the same way: the switcher shows the
  answer as whole, and `/join` finds a thread not joined by its ID only.
- What would settle it: the spec marking a partial answer, or a lookup
  by title.
- Code and test: `internal/ui/join.go` (`joinEnded`, `// N153:`);
  `TestN153_PartialListingNoRoom`.

### N154. Where the position of missing messages sits when the tip's top is above every record delivered (ours)

Not a spec question: a choice of ours on how the client counts (found by
the reviews of `fix/missing-after-position`).

- The fix keeps, per room, a position `P` ("messages may be missing after
  `P`", design §4.5), set at a reconnect without history to the newest
  position the room reached: the greatest `log_id` of a record delivered
  to it. A tip's top, the checkpoint C, is the room's `latest_log_id`
  (§4.3.5 step 4) and may be above every record delivered in this run: a
  quiet room restarted at a saved checkpoint seeds an empty tip there.
  With `R` at C, `P` below `R` would read the counts exact while what was
  sent while away is missing; before the fix the "no history" row sat no
  lower than the tip's top, so these counts were a lower bound.
- Question (ours): is the tip's top a position the room reached, for `P`?
- Interim, decided by the user (2026-12-18): yes. `P` is set no lower
  than the top of the room's tip, as the row is placed. Eviction sets `P`
  only for a room without a tip, so it is unchanged.
- Code: `internal/store/view.go` (`markMissing`).
- Tests: `TestN154_MissingAtTipTop`, `TestN154_LowerAtSeededTipNoHistory`.

### N155. Whether a recovery that queues another for a newer head clears the position of missing messages (ours)

Not a spec question: a choice of ours on how the client counts (found by
the second code review of `fix/missing-after-position`). The brief's Stop
and ask names the case: a recovery that completes without having loaded
everything after `P`.

- A frame during a recovery (a `room_update`) may report a
  `latest_log_id` above the recovery's H. The recovery completes at H and
  queues another for the records between, which were neither delivered
  live nor loaded. Clearing `P` at the first completion read the counts
  exact (the tip reaches `R`) while those records are missing.
- Question (ours): does that first completion clear `P`?
- Interim, decided by the user (2026-12-18): no. `P` stays until a
  recovery completes that queues no other; until then a count at
  `R <= P` is a lower bound. A count past `P` falls to the tip and floor
  rule, as for any room behind its head.
- Code: `internal/client/recover.go` (`complete`).
- Tests: `TestN155_LowerUntilFollowUpRecovered`.

### N156. The order of `room_update joined` and a join's answer, and a join of a room already joined (§4.2.2, §4.2.3)

Clarification needed (upstream).

- Spec: the §4.2.2 example shows the `room_update` with `joined`
  before the `room_join` answer, but no rule in §4.2.2 or §4.2.3
  requires that order, and neither says
  what a server sends for a join of a room the account has already
  joined (an empty answer, a row, an error).
- Interim answer (M3.1d4, B4, B8, B10, decided by the user,
  2026-12-18): either order opens the room, with no `joined` text. After
  an empty answer with no row, the follow waits with no time limit while
  the connection lasts, and shows no text.
- A write that joins first (slice M3.10k1, `docs/briefs/M3.10k1.md`, B3 and
  B5): an empty answer with no record counts as joined, until a room list or
  `left` says otherwise, and a message goes. An error to the join says
  nothing when the rows show the room joined by then. Where the server
  refused the room list no row can say so, and an error to a join of a room
  already joined fails the post.
- A reaction waits there (decided by the user, 2026-12-25; B5). It sends my
  whole set (§4.7), and a room not joined sends no changes, so one I made
  meanwhile in another client would be undone. It goes once the room has its
  row and its recovery ran, with the set that brought; with no row 30 s after
  the join's answer it goes with the set as last read. What is queued behind
  it waits too. Where the server refused the room list no row can come, and
  it goes at once.
- An edit and a deletion wait there as a reaction does (slice M3.10k2,
  `docs/briefs/M3.10k2.md`): they are built on the message as the recovery
  brought it. A new thread's `room_set` goes at the answer.
- A `/join` queued when a write's join of the room was answered on this
  connection is done, with no second `room_join`.
- What would settle it: the spec fixing the order, and saying what a
  join of a joined room answers.
- Code and test: `internal/ui/joinfollow.go` (`followJoined`,
  `// N156:`); `TestN156_EitherOrderOpens`. For a write:
  `internal/client/joinwrite.go` (`joinedNow`, `rowBy`, `joinReply`);
  `TestN156_ReactionWaitsForTheRoom`, `TestJoinEventOrders`,
  `TestJoiningWriteStates`, `TestReactionWithoutARoomList`,
  `TestChangeJoinsFirst`, `TestChangeChecksAfterTheRecovery`,
  `TestThreadJoinsFirst`, `TestChangeJoinStates`,
  `TestEveryChangeJoinStates`.

### N157. How a reply's `retry_after` combines with an id-less one in force (§1.1)

Clarification needed (upstream).

- Spec: §1.1 puts "clients wait for the delay before they reconnect"
  under the id-less error. It does not say whether a reply's
  `retry_after` (to `auth`, `room_list`) binds the reconnect or only its
  request, nor how it combines with an id-less wait in force: the
  longer, the latest or the sum.
- Interim answer (the user's choice, 2026-12-18): the longer of the
  two, with the longer one's message as the reason (a tie goes to the
  reply). Unlike N61's
  "latest wins" for two id-less errors.
- What would settle it: the spec saying what a reply's `retry_after`
  binds, and how two waits combine.
- Related: N61, N119.
- Code and test: `internal/client/loop.go` (`endWaitLeft`);
  `TestN157_IdRetryAfterWaitsTheLonger`.

### N158. A write that a server older than its version would misread (§4.2.2, §4.2.4)

Ours, not a spec question.

- Facts (protocol/HISTORY.md): from v10 `room_set` merges, so a field left
  out keeps its value; before, a field left out was cleared, so a change
  of the title alone cleared the description. From v7 `room_join` and
  `room_leave` may take a `user_id`; before, they took none, so an add or
  remove would join or remove the user who asked.
- Question: what does a client do with a write that a server older than
  its version would misread, and a client that targets v11 and stays
  compatible with v10 can meet one (a server frame says `apron` 9 or
  6)?
- Interim answer (the user, 2026-12-18, M3.2a1, B9): a change (`room_set`
  with `room_id`) is never written to a server whose frame says `apron`
  below 10, and an add or remove (`room_join` or `room_leave` with
  `user_id`) never to one below 7. One never sent ends with the client's
  own error (`ErrOldServer`, words for a2 to a4), never written and never
  sent as a `command`, as N146's no-rooms case; one that may have run
  (written before, or stalled) fails as N146's do, as `NoRoomsCapability`
  (`TestN158_SentThenOldServer`). A create is written whatever the
  version. A write queued before the server frame waits for it. A frame
  with no `apron` counts as too old: the safe reading of a missing
  required field (spec 3.1).
- What would settle it: nothing needs the spec; a server frame that
  names the versions it keeps.
- Related: N146.
- Words (slice M3.2a3, B11, B12; the user, 2026-12-19): `/rename` and
  `/topic` on a server whose frame says `apron` below 10 (none counts as
  below) say `<server> is too old to rename rooms: nothing sent` (`… to
  change topics …`), a warning, the draft kept, and never send the line
  as a `command`; one queued before the frame and ended with
  `ErrOldServer` says `could not rename #ops: <server> is too old to
  rename rooms` (`could not set the topic of #ops: <server> is too old
  to change topics`, and so for a clear). A change that may have run and
  failed as `NoRoomsCapability` on a frame that has `rooms` (so the
  cause was the version) says `/rename #incidents failed: <server> is
  too old for that now; it may have changed already`. Test:
  `TestN158_RenameTopicOldServer` (`internal/ui`).
- Words (slice M3.2a4, B6, B10; the user, 2026-12-19): `/invite` and
  `/remove` on a server whose frame says `apron` below 7 (none counts as
  below) say `<server> is too old to add people to rooms: nothing sent`
  (`… to remove people from rooms …`), a warning, the draft kept, and
  never send the line as a `command`; one queued before the frame and
  ended with `ErrOldServer` says `could not add carol to #ops: <server>
  is too old to add people to rooms`. An add or remove that may have run
  and failed as `NoRoomsCapability` on a frame that has `rooms` says
  `/invite @carol failed: <server> is too old for that now; it may have
  been added already`. Test: `TestN158_InviteRemoveOldServer`
  (`internal/ui`).
- Code and test: `internal/client/outboxstep.go` (`tooOld`, `lacks`);
  `TestN158_OldServerRoomWrites`, `TestN158_SentThenOldServer`.

### N159. A server frame without `status`, and the mutes (§3.1, §3.3, §4, §4.5.2, §4.5.4)

§3.1 says each server frame fully replaces the previous one on the
connection, and that clients update their feature UI but must not remove
content they already show. §4.5.4 names only the sign-in as the point
where a client drops the statuses and mutes it kept and where the server
sends the mutes in effect. On what still comes, the text pulls both ways:
§4.5.2 has clients take the user's own chosen status from `you`, and
§4.5.4 has them apply the notifications that arrive, while §3.3's `User`
puts `status` under the `status` capability, and §4 has a client fall back
when a capability is not listed.

- Question (upstream, clarification needed): (a) does a later frame
  without `status` end the mutes and the chosen status, or only hide the
  feature? (b) When a later frame on the same connection lists `status`
  again, how does a client learn the mutes in effect, since §4.5.4 sends
  them only after an `auth` result? (c) Does a client apply a `status`
  notification from a server whose current frame does not list
  `status` (§4's table puts it under that capability), or the `status` of
  a `you` from it, in a `user` notification, a `me` reply or the `auth`
  result, also when the server never listed `status`?
- Interim (fix/status-drop-keeps-mutes, 2026-12-19): (a) such a frame
  drops both: the mutes (everything and each room) and the chosen
  status, so `Quiet` and the muted rooms' `RoomScope` go out unmuted; a
  request with mute, or a `me` request with status, still waiting ends
  as `NoMutes`, and its reply is not applied. The first frame of
  a connection leaves the mutes kept from the last connection to the
  sign-in that follows it, which drops them under the N102 hold, so
  nothing goes out before Live (`TestN159_FirstFrameLeavesMutesToSignIn`;
  `TestN102_MutesKeptOverSignIn` pins that nothing is sent in between).
  (b) none are known until the server sends one, or until the next
  sign-in (`TestN159_ListedAgainApplies`,
  `TestN159_LateEchoListedAgainApplies`). (c) no
  (fix-status-after-drop, 2026-12-26): while the frame in force when it
  is handled lists no `status`, a `status` notification changes nothing
  in force (no mute kept or ended, no request marked as echoed), nor does
  `you.status` in a `user` notification, in a rename's `me` reply and in
  the `auth` result; the rest of that `you` applies. The first one on a
  connection logs one debug line without its values.
  - Held (the user, 2026-12-26): a server may list `status` only in a
    frame after the sign-in (§3.1; N19 has one documented to send a
    reduced frame first). So while no frame of the connection has listed
    `status`, what comes from the `auth` result on is held: the latest
    status your `you` carried, and the mutes, by the rules and limits of
    those in force. The first frame that lists `status` puts them in
    force. Another account (§3.3.3) drops what is held of the previous
    one, and it ends with the connection.
  - Ignored for good: a mute before the `auth` result, and anything once
    a frame of the connection has listed `status`: a later frame that
    lists it again brings none of it back.
  - A server that lists `command` but not `status` gets `/mute`,
    `/unmute` and `/status` as commands. A `status` or a `you.status` it
    sends in answer is held or ignored like any other, so the mute or the
    status never shows or takes effect here unless a first frame lists
    `status` (the user, 2026-12-26: ignoring is right; docs/GUIDE.md says
    so).

  A switch to another account drops the mutes too, and a request with
  mute still waiting then reports its reply as not echoed (N110,
  `TestN110_AnotherAccountReplyNotEchoed`).
- Decided by the user (2026-12-19, PR #445): the first frame's
  exception stays. The brief asked to clear the mutes whenever any are
  kept; the exception leaves them to the sign-in that follows, so until
  a sign-in on the new connection succeeds, the last pause stays on
  screen. The upstream questions above keep their interim answers.
- Code: `internal/client/loop.go` (`applyServer`),
  `internal/client/bell.go` (`dropMutes`, `statusNotice`),
  `internal/client/mute.go` (`noMutes`), `internal/client/status.go`
  (`heedsStatus`, asked by `statusNotice` in `bell.go` and by
  `youStatus`, which `identity.go`, `name.go` and `signin.go` call;
  `heldStatus`, `applyHeld`).
- Tests: `TestN159_FirstFrameLeavesMutesToSignIn`,
  `TestStatusDroppedClearsMutes`, `TestStatusKeptKeepsMutes`,
  `TestN159_DropEndsWaitingMutes`,
  `TestN159_DropEndsWaitingStatus`,
  `TestN159_DropClearsThreadAndTimedPause`,
  `TestStatusDroppedWithCapability`,
  `TestStatusMuteLimitLineAfterDrop`; for (c),
  `TestN159_StatusIgnoredWhenNotListed`,
  `TestN159_RenameReplySetsNoStatus`, `TestN159_SignInSetsNoStatus`,
  `TestN159_IgnoredMutesLogNoLimit`, `TestN159_UserNoticeKeepsTheRest`,
  `TestN159_ListedAgainApplies`, `TestN159_SignInReadsTheLatestFrame`,
  `TestN159_LateEchoListedAgainApplies`, `TestN159_IgnoredLoggedOnce`,
  `TestN159_IgnoredInvisibleSendsReads`, `TestN159_BeforeTheSignIn`;
  for what is held, `TestN159_HeldUntilListed`,
  `TestN159_HeldInvisible`, `TestN159_HeldListedBeforeLive`,
  `TestN159_HeldLatestWins`, `TestN159_NotHeld`,
  `TestN159_HeldOfAnotherAccount`, `TestN159_HeldEndsWithTheConnection`,
  `TestN159_HeldMutesCapped`.

### N160. Muted rooms past a bound, and a `status` with an invalid `room_id` (§2.4, §4.5.3, §4.5.4)

§4.5.3 says clients apply a `status` they receive as their own setting,
and §4.5.4 that they apply the mutes that arrive after a sign-in. The
spec sets no client limits (N37), and §2.4 says a `room_id` must not be
empty or hold whitespace or control characters, but not what a client
does with such a one in `status`.

- Question (ours): how many muted rooms does the client keep from a
  server, and what does it do with a `status` whose `room_id` is not a
  room id?
- Interim (the user's choice, 2026-12-19, fix-client-status-timers-growth):
  a mute of a room not yet muted is kept only while fewer rooms are
  muted than the store's room limit (`Limits.Rooms`, 5 000 by default)
  and the muted rooms' ids, the new one included, add up to at most
  1 MiB. A change to a muted room and every unmute apply at any bound.
  The first refusal logs one line until the mutes are dropped (N159). A
  timed mute that ended by the client's clock still counts until it is
  unmuted or dropped (N103). Past the bound the client does not apply
  what the server holds: the refused room rings, and it is not learned
  again until the next sign-in, even once other rooms are unmuted. The
  user's own mute refused at the bound is no echo: its result takes
  N110's "nothing changed" path. Mutes held until a frame lists `status`
  have the same bounds (N159 (c), `TestN159_HeldMutesCapped`). A `room_id`
  that is present but not a valid room id (`proto.ValidOpaqueID`), an
  empty one, a JSON null or a non-string included, changes no mute; only
  an absent one is the mute of everything, as before.
- Code: `internal/client/bell.go` (`statusNotice`, `muteRoom`,
  `dropMutes`); docs/DESIGN.md §4.6, "Muted rooms".
- Tests: `TestStatusMuteInvalidRoomIgnored`,
  `TestStatusInvalidRoomIgnoredEverywhere`,
  `TestStatusMutedRoomsCapped`,
  `TestStatusMutedRoomIDBytesCapped`,
  `TestStatusMutedRoomsCapDefault`,
  `TestStatusMuteBytesFollowUnmute`,
  `TestStatusMuteLimitLineAfterDrop`,
  `TestStatusMuteLimitAtSignIn`,
  `TestStatusOwnMuteAtLimitNotEchoed`,
  `TestStatusOwnChangeAtLimitEchoed`,
  `TestStatusAndRoomsToggleVolume`. They keep the
  brief's names (its reproducing tests), not `TestN160_`.

### N161. Whether a `room_update` from a server without `rooms` is applied (§1, §4, §4.2.3)

Open, interim. Not seen on a real server; found by reading.

- Facts: §1 ("Unknown names") says a client ignores what it does not
  know, and §4 says the capabilities a server lists are the ones it
  offers. §4.2.3 defines `room_update` in the section of `rooms`, as the
  push that follows `room_list`. §3.1 says the latest `server` frame
  replaces the last one. Nothing says what a client does with a
  `room_update` from a server that does not list `rooms`.
- Question: is it applied as if the server had listed `rooms`, or
  ignored?
- Interim answer (the user, 2026-12-19, fix joined-rooms-cap): it is
  ignored whole while the latest server frame lacks `rooms`: nothing of
  it reaches the store, the sidebar, the tracking or the read state. A
  Debug log line says so, once per connection. A server that learns its
  rooms from messages (N6, N62) keeps no joined list a `room_update`
  could add to.
- When a later `server` frame drops `rooms` on a live connection, the
  rows already listed stay; the `room_update`s that come after it, their
  `left` too, are ignored until the next listing (a new connection, or
  a frame that lists `rooms` again).
- What would settle it: the spec saying whether `room_update` can come
  without `rooms`. Clarification needed from upstream (the user raises
  it).
- Related: N6, N62.
- Code and tests: `internal/client/loop.go` (the `room_update` case);
  `TestN161_RoomUpdateWithoutRoomsIgnored`,
  `TestN161_LaterServerFrameDropsRooms`,
  `TestN161_RelistNotSentAfterRoomsWent` (a one-room relist asked for
  again, or noted dropped rooms, do not outlive `rooms`),
  `TestRoomListFullListingSupersedesRelists` (the relists in flight are
  forgotten when `rooms` goes, and a late reply is dropped).

### N185. A read cursor of an `invisible` user (§4.5.1, §4.6)

- Facts: §4.5.1 lets a user appear offline to others with `invisible`.
  §4.6 says servers MAY keep a user's read cursor and relay
  `read_message_id` to the room, and names no status that stops it. A
  cursor relayed to the room's members shows them that the user is there.
  protocol/extensions/ext_settings.md says that, whatever the setting,
  the server MUST NOT send the `read_message_id` of a user whose chosen
  status is `invisible` to other users: with `ext:settings` it is the
  server's part.
- Question: does that hold for a server that does not list
  `ext:settings` too, where §4.6 leaves the delivery to server policy?
- Interim; the user's choice, 2026-12-22 (M3.8a2, brief B4): while the
  chosen status is `invisible`, or it is asked for and not answered, none
  is sent, `/read` included; it goes when the status changes. An unknown
  status is not `invisible`, and one that comes while the server frame
  lists no `status` is not in force, so it holds nothing back (N159 (c),
  `TestN159_IgnoredInvisibleSendsReads`, `TestN159_HeldInvisible`). The
  choice was made before the extension's rule was noted here; it also
  covers a server that does not follow it.
- Read from aprond's code (`b9ca7aa`), not observed: it relays a cursor to
  the whole room without looking at the status. It lists `ext:settings`
  only with a private-room limit set; with one, this departs from the
  extension, and without one it is the question above.
- Code and tests: `invisible` in `internal/client/cursorsend.go`;
  `TestN185_InvisibleSendsNoCursor`, `TestCursorInvisible`.

### N186. What a connection that starts unattended reports as `idle` (§4.5.3)

- Facts: §4.5.3 says `idle` is "the number of seconds since attention
  stopped". A client that waits before it reports "SHOULD send the seconds
  since the last input"; clients "do not wait on a connection that starts
  unattended", and for that one no other number is named. Servers may push
  for mentions since the time that `idle` reports (§4.9.3).
- Question: where the terminal lost focus after the last input, does such
  a connection report the seconds since the last input, or since the focus
  left?
- Interim; the user's choice, 2026-12-22 (M3.9a, brief B3): since the last
  input, as for every other report.
- The consequence: last key 250 s ago, focus lost 10 s ago, a reconnect now
  reports 250. A server may then push a mention of the 240 s between, which
  was on screen and marked read.
- Smaller, the same section: §4.5.1 speaks of "a server without `idle`",
  and nothing says how a client learns that, or what such a server answers.
  Here a report it refuses is not asked again (brief B7).
- Code and test: `idleStep` in `internal/client/idle.go`;
  `TestN186_FocusOutAtSignInCountsFromLastInput`.

### N187. A typist with a shared name, shown by the ID alone (§3.3.1)

- Facts: §3.3.1 says clients "SHOULD show a user as `Name (@user_id)` where
  there is space" and "MUST do this when they know another `user_id` with
  the same name". The status bar's typing part (§4.6) cuts a name to 16
  cells, and has room for little more.
- Question (ours): does the ID alone, which tells the two apart but leaves
  the name out, do for this one place?
- Interim; the user's choice, 2026-12-22 (M3.9b1, brief B2): yes,
  `@mallory is typing…`. The user confirmed it that day, with the MUST
  known. The pane keeps `Name (@user_id)` (N86).
- Which users count here, also the user's choice, 2026-12-22: the people of
  the index and the room's other typists, by their name or their `user_id`,
  and the authors the pane tells apart, by their name or their `user_id`
  (N86). A user the index knows only as a sender, or as a member past its
  cap, counts as its people do, by the name the index keeps (N86), whether
  or not the pane holds a message of theirs (fix `fix/shared-names-count`).
- A typist whose `user_id` changed (a guest who registered: `guest_1234`,
  then `ada`, both named Ada) is one person with their messages under the
  earlier ID, by the room view's links (N87). Until fix
  `fix/shared-names-count` the pane counted them as someone else with the
  name while it held such a message (found by the slice's re-check; the user
  accepted it then, 2026-12-22).
- Cost: the bar doesn't say whose ID it is; the pane does, for one who has
  written there.
- Found to depart from the MUST by the slice's spec review, 2026-12-22.
- Code and test: `typistName` in `internal/ui/typing.go`;
  `TestN187_SharedNameShownByID`, `TestN187_SenderHasTheTypistsName`,
  `TestN187_EarlierIDInThePaneIsTheTypist`.

### N188. Which message ends its author's typing (§4.6)

- Facts: §4.6 shows a user as typing "until a new message from the user
  arrives", and does not say what is new. A `message` notification also
  carries edits, deletions and moves (§4.4), each a snapshot with a later
  `log_id`; a `message_id` equals the `log_id` of its creation. One without
  a `message_id` is a transient notice (§3.5.3).
- Question: which of these end the author's typing, and does a message
  that arrives a second time, or late?
- Interim; the user's choice, 2026-12-22 (M3.9b1, brief B4): one whose
  `log_id` equals its `message_id`. The same message delivered again ends
  it, and so does an original that arrives after its edit. An edit, a
  deletion, a move and a notice end nothing.
- Cost: a message delivered again while its author types the next one
  hides them until their client's next `typing`.
- What would settle it: the spec saying which `message` is new here (the
  user raises it).
- Related: N189, N66.
- Code and test: `typingMessage` in `internal/client/typing.go`;
  `TestN188_OnlyAnOriginalMessageEndsTyping`.

### N189. A message in another room than the typing (§4.6)

- Facts: `typing` comes with a `room_id`, and a thread is a room of its
  own. "Until a new message from the user arrives" (§4.6) names no room.
- Question: does a new message in one room or thread end its author's
  typing in the others?
- Interim; the user's choice, 2026-12-22 (M3.9b1, brief B4): no, only in
  the message's own room or thread. A user can type in one from one device
  while they post in another.
- What would settle it: the spec saying "a new message in that room" (the
  user raises it).
- Related: N188.
- Code and test: `typingMessage` in `internal/client/typing.go`;
  `TestN189_MessageEndsTypingInItsRoomOnly`.

### N190. A `typing` that is no whole number of seconds (§4.6)

- Facts: §4.6 gives `typing` in seconds, with `8` and `0` as examples, and
  says absent fields change nothing. It gives neither a type nor a range.
- Question: what does a client do with a negative value, one that is no
  number, or a fraction?
- Interim; the user's choice, 2026-12-22 (M3.9b1, brief B3): one that is
  negative or no number counts as absent: it starts and ends nothing, and
  the `read_message_id` beside it is still taken. A fraction counts, as
  that part of a second.
- What would settle it: the spec giving the type and range (the user
  raises it).
- Related: N188.
- Code and test: `TypingSeconds` in `internal/proto/types.go`, `takeTyping`
  in `internal/client/typing.go`;
  `TestN190_TypingThatIsNoTimeCountsAsAbsent`.

### N191. A client's `typing` while `invisible` (§4.5.1, §4.6)

- Facts: §4.5.1 lets a user appear offline to others with `invisible`.
  §4.6 has a client say that its user types, and servers MAY relay it to
  the room; it names no status that stops either. A relayed `typing`
  shows the room's members that the user is there.
- Question: does a client send `typing` while its user is `invisible`, or
  is holding it back the server's part?
- Interim; the user's choice, 2026-12-22 (M3.9b2, brief B5): none is sent
  while the chosen status is `invisible`, or it is asked for and not
  answered. A room already told gets a `typing` of 0, which may follow the
  request. An unknown status is not `invisible`, nor is one that comes
  while the server frame lists no `status` (not in force, N159 (c); the
  same `invisible` check as N185's, whose tests cover it).
- Read from aprond's code (`3b08304`), not observed: it relays a `typing`
  without looking at the status.
- Related: N185.
- Code and test: `typingSendStep` in `internal/client/typingsend.go`;
  `TestN191_InvisibleSendsNoTyping`.

### N192. A `typing` for the default room without `rooms` (§3.5.1, §4.6)

- Facts: §3.5.1 lets a `message` leave out `room_id`, and it then goes to
  the server's default room. §4.6 shows a `room_id` in every `activity`
  request of its examples, and does not say whether it may be left out.
- Question: on a server without `rooms`, may a client send `typing` for the
  default room without a `room_id`?
- Interim; the user's choice, 2026-12-22 (M3.9b2, brief B12): with the
  server's own row current nothing is sent, though `Enter` posts there. In a
  room that was found, typing is sent.
- Not observed: no server without `rooms` is in use.
- Related: N6.
- Code and test: `messageDraft` in `internal/ui/typingsend.go`;
  `TestN192_ServersOwnRowSendsNoTyping`.

### N193. Which addresses are an Apron link's `https` form (A.4, §5.4)

- Facts: A.4 writes the form as `https://link.apron.chat/#` and then the
  keys. It does not say what a client does with an address on that host
  that is written otherwise: with `http`, capitals, a port, a dot after the
  host, or a path before the `#`. Such an address may still carry a
  `token`.
- Question: which of these are Apron links?
- Interim; the user's choice, 2026-12-22 (M3.10a2, brief B12: "one whose
  host is `link.apron.chat`"): any `http` or `https` address on that host,
  whatever its case, port or path, is never given to a browser, so no token
  in it reaches one. Nor is it given to the program `$BROWSER` names
  (M3.10c, brief B3), which may open it on another device.
- What is followed (the user, 2026-12-23; M3.10a3, brief B4): only the
  spec's form, `https://link.apron.chat/#` and the keys, capitals in the
  scheme and host aside, also with no slash before the `#`, and
  `apron:?`. Any other address on the host (`http`, a port, `:443` too, a
  user name, a dot after the host, a path, a `?` before the `#`, no `#`)
  is only copied.
- What would settle it: the spec saying how the form is recognized (the
  user raises it).
- Code and test: `apronLink` and `mayOpen` in `internal/ui/links.go` and
  `readApron` in `internal/ui/apronlink.go`, which finds the form by
  `sanitize.CutApron` (`internal/sanitize/hosts.go`);
  `TestN193_AnyAddressOnTheApronHostIsOnlyCopied`,
  `TestN193_OnlyTheSpecFormIsFollowed`,
  `TestN193_EnvBrowserNeverGetsTheApronHost`.

### N194. An upload's `url` on another origin, or relative (§4.8, §4.8.4)

- Facts: §4.8.4 has the server set `url` to the file that it hosts, and
  clients show a link to it. §4.8 describes an embed's `url` as "where a
  click goes, or the live text (§4.8.5); the server's own for upload and
  live text", and §4.8.2 says "The server owns `embed_id` and the `url` of
  an upload or of live text", which it ignores in requests. None says that
  the address is absolute or on the server's origin, nor what a client does
  with one that is not.
- Question: does "the server's own" mean an address on the server's origin,
  or only that the server sets it? If the second, does a client offer one on
  another origin, and does it resolve a relative one against the server's
  address?
- Interim (M3.10a2, brief B5): the links view lists the address, whatever
  its origin, under a line with its host, and fetches nothing. A relative
  one, such as `/f/abc`, is `not a web link` and is only copied, not
  resolved. In an address that is no web address, what a terminal without
  mode 2027 can't draw as sent is percent-encoded (brief B16), and each host
  outside ASCII, with its userinfo, is listed and copied in ASCII, not as sent
  (fix-unopenable-url-host; docs/DESIGN.md §9.3, step 1). An empty
  `url`, or one of white space only, counts as a pending upload's. Since
  slice M4.6a (B8, B12) the same holds for the `url` of every embed with a
  card, so of every kind but `append`; an empty or blank one is no address.
- Read from aprond's code (`b9ca7aa`, `fileURL`), not observed: its `url`
  is its base address and a path, so absolute.
- What would settle it: the spec saying that `url` is absolute, or what it
  is relative to (the user raises it).
- Related: N23, the same for `write_url`.
- Code and tests: `linksOf` in `internal/ui/links.go`, and `embed.link` in
  `internal/ui/embeds.go`, which decides what counts as an address for the
  view and for the cards' hint (M3.12a, M4.6a);
  `TestN194_UploadAddressListedAsSent`; the blank one in `TestLinksNone` and
  `TestCardHintMatchesLinks`; the other kinds in
  `TestOtherCardHintWhereListed` and `TestLinksOtherEmbeds`.

### N195. An Apron link whose keys, `server` or `room` can't be read (A.4, §2.4, §5.4)

- Facts: A.4 has the keys read as `application/x-www-form-urlencoded`, the
  first value of a repeated key used and unknown keys ignored. It does not
  say what a client does with a pair that does not decode (`%zz`; a `;`,
  which some readers split on), with a first `server` that is empty or
  no address, or with a first `room` that §2.4 does not allow as a
  `room_id` (white space, a control character, invalid UTF-8). §2.4 allows
  the blank U+2800 in a `room_id`, and it is drawn as a space.
- Question: is such a link followed in part, or not at all?
- Interim; M3.10a3, brief B5: not at all. It is only copied, and no later
  `server` is tried. For `server` this is what the web client does.
- Interim for `room` (the user, 2026-12-23; brief B5): the same for one that
  is no `room_id` or holds U+2800, and no later `room` is tried. Shown as a
  room's name, words with blanks between them would read as the client's own
  in its heading and warning. An empty `room` stays "names no room" (brief
  B7).
- In a message such a link keeps its address, with no short label (slice
  M3.10f).
- What that costs and leaves: a real room whose ID holds U+2800 can't be
  followed, only copied. An ID without blanks, such as
  `ops_on_Example_Chat`, is still shown as a name, and so is one with other
  invisible characters, which are not drawn: refusing those too would refuse
  a room whose ID has an emoji's variation selector.
- What would settle it: the spec saying what an invalid link is.
- Code and test: `readApron` in `internal/ui/apronlink.go`;
  `TestN195_UnreadableLinkIsNotFollowed`, `TestLabelWhereALinkLeads`.

### N196. How often a client may send `typing` (§1.1, §4.6)

- Facts: §4.6 has a client send `activity` when its activity changes, and
  show a user as typing for up to the `typing` seconds. It names no time
  after which a client repeats it, and no limit on how often it is sent.
  §1.1's `retry_after` answers a request by its `id`; `activity` is a
  notification, and an error without an `id` doesn't say what it is for.
- Question: how often may a client send `typing`, how does a server that
  limits it say so, and what does the limit count (stops too; by
  connection, user or address)?
- Observed 2026-12-23, on the public demo: after steady typing, with a start
  every 6 s, a private notice in the room: "Typing updates are limited to 10
  per minute, so others may not see you typing for a moment." How it counts
  is not known.
- Read from aprond's code (`b9ca7aa`, `admitActionLocked`), not observed: it
  counts each `typing`, a stop too, by user, together with reactions, joins
  and profile edits: 120 at once, then 2 a second. One over that is dropped,
  and nothing is said.
- Interim; the user's choice, 2026-12-23
  (docs/briefs/fix-typing-send-limit.md, F1 to F4): a start is `typing: 15`,
  sent again at the first change 12 s after it. At most 8 updates, starts
  and stops together, go in any 60 s, for all rooms of the session, over its
  reconnects and account changes. A start goes only where its stop fits too;
  one held back is dropped. A new session starts at 0.
- What would settle it: the spec giving a rate, or a way for a server to
  name its limit (the user raises it).
- Related: N61, N119.
- Code and test: `typingSendStep` in `internal/client/typingsend.go`;
  `TestN196_TypingUpdatesAreCappedPerSession`.

### N197. Which rooms not joined are known, and for how long (A.3, §4.2.1, §4.2.3)

- Facts: A.3 lets a client show a `#id` that refers to a known room with its
  title, and has unknown IDs render as written; it does not say what "known"
  is. §4.2.1 lets a server list only the most recently active rooms in
  `not_joined`, so a room a list leaves out may still be there. Nothing tells
  a client that a room it has not joined was deleted or made private. §4.2.3
  sends the new and edited threads of a joined room to its members in
  `updated`, also to those who did not join the thread.
- Question: is a room known once a list named it, until when, and how does a
  client learn that a room not joined is gone?
- Interim (docs/briefs/M3.10d.md, B2, the user's choice, 2026-12-23, and B5;
  docs/briefs/M3.10e.md, B5, B12, B13): a room or thread that a list of rooms
  or threads not joined named since the sign-in, or that the server answered
  an ask about (`room_list` with `room_id`, only from `not_joined`), is known;
  those of earlier lists and asks up to 500. A list that no longer names it
  does not take the title away. A known room is drawn in a message as `#` and
  its title in place of the ID, where the title can name one room (slice
  M3.10g, docs/briefs/M3.10g.md; DESIGN 4.3), else by its ID. While a room is
  known, a sidebar room whose title reads as its ID is drawn by its own ID (the
  user, 2026-12-24).
- What an ask teaches: the title, the private flag and a thread's room of the
  asked ID; nothing when the server does not confirm it (N164), nor from a
  record with an invalid `log_id`, as `updated` with one renames nothing. An
  `Enter` ask (slice M3.10j2) teaches the same, also when a key cancelled it:
  the next `Enter` then opens the room with no ask
  (`TestN197_EnterAskKnows`).
- What `updated` teaches (spec 4.2.3; the user, 2026-12-23): the new title of a
  room already known and outside the sidebar, at once; a title taken away
  leaves the ID. It teaches no unknown room. The latest to arrive counts, and a
  list's event sent again does not take a rename back.
- The older of two records (§2.3: the greatest `log_id` counts, whatever the
  arrival order; the user, 2026-12-23): an ask's answer or an `updated` with an
  older `log_id` than the record the store holds for the room does not undo it,
  and the newer record's title is told, also for a room not known before the
  answer. One without a `log_id` counts as it arrives (N2).
- What still departs from §2.3: a list's answer counts as it arrives, also with
  an older `log_id` than an `updated` before it, as its records are not
  compared with the store's. Nor is the record of a list's or an ask's answer
  stored, so an older `updated`, or an ask's older answer, that comes after it
  counts. Each needs a server that sends an older record after a newer one; not
  observed.
- What stays old: a room deleted or made private since may show its last title
  until the sign-out. A rename shows only once a new list names the room when
  no `updated` reaches you: one made while the connection was down, of a
  top-level room not joined, of a thread of a room not joined, or of a private
  thread not joined (§4.2.3: a thread's changes go to the members of the
  parent, but not a private thread's). `Ctrl+K` rows and `/join` with a title
  go by the last list.
- Related: N80, N147, N164.
- Code and tests: `learnList` and `learnTold` in `internal/ui/roomtitles.go`,
  `askAnswer`, `tellRenamed` and `newestRecord` in
  `internal/client/askrooms.go`; `TestN197_KnownRoomStays`,
  `TestN197_AskOrders`, `TestN197_AskAnswerOlder`.

### N198. Two frames with one `id` on one connection: one reply or two (§1.1, §1.2)

§1.1 says a request "gets exactly one reply", and §1.2 "The server handles
concurrent duplicates as one request". Neither says whether two frames with
one `id` get one reply or two, nor which frame an error belongs to. The
client writes such a second frame for a retry of a stalled entry.

- Question (upstream, clarification needed): one reply or two; and if two,
  which frame each answers.
- Interim (fix-late-command-answer, the user, 2026-12-23): a result is
  final. After an error one more reply is awaited, never more than frames
  written. An error is taken as the newest write's (§1 "Order": replies in
  any order). A late result is taken because on a server that does not
  deduplicate, sending again would run the write twice.
- A move, a deletion and a reaction are the exception (fix-refused-actions-end,
  F1): one ends at its first error, and the reply to its other frame is not
  awaited. Cost: on a server that refuses one frame and does the other, the box
  says `not moved to #ops` of a move that was done; the room then shows it
  done.
- Cost: if the server sends one error for both, one write stays open: after
  a `retry_after` the entry is marked `MayBePosted`, and a hold may be set,
  though nothing ran.
- A reply of no known shape uses up one of the replies `internal/proto`
  waits for, but the client counts it as no answer, so the write stays open
  until the connection ends.
- Observe on aprond: what a retry of a stalled write gets. Nobody has observed
  it yet.
- Code: `resolve` (`internal/proto/conn.go`), `answered`
  (`internal/client/outboxunanswered.go`).
- Tests: `TestN198_ErrorThenOtherReply`, `TestN198_OddReplyThenOtherReply`,
  `TestN145_OpenWriteOddReplies`, `TestN198_ActionEndsAtFirstError`.

### N199. History of a room not joined (§4.3, §4.2.1, §5.3)

§4.3 does not say whether `history` answers for a room the user has not
joined. §3.4 says a connection receives the deliveries of the rooms its
user joined, and §4.2.1 lists rooms not joined, so a user can learn of one
without being in it. For a room the user cannot see, §5.3 does say what
comes: the same `invalid_params` as for an ID that does not exist, so a
private room and an unknown one look alike on purpose.

- Question (upstream): does `history` answer for a room that is visible
  (§4.2.1 `not_joined`) but not joined?
- Interim (slice M3.10h): the client asks, only when the user asks to read
  the room. Any refusal, an invalid page or no answer fails that read,
  keeps what was loaded and reports the server's message apart from the
  reason. It is asked again only by an ask, after a room list (a
  reconnect's, or a new one on the live connection), or when a
  `room_update` brings a floor past the position or names the room in
  `left`. No request for the head has a `before`: H is the reply's
  `latest_log_id`,
  one of the sources §4.3.5 step 2 allows, since a room record's may be old
  for a thread (§4.2.3); step 3's `before: H` is a recovery's.
- The UI (slice M3.10i) asks when `Enter` in the switcher opens a room not
  joined, when `Enter` on an Apron link or a `#room_id` to a known one does
  (slice M3.10j1), and there at `/refresh`, at `Enter` on a failure row and at
  the menu's `Read the room again` (slice M4.1e3, `docs/briefs/M4.1e3.md`). A
  failed read shows the server's message, sanitized, else the reason, in the
  status bar while the room is in view: `can't read #ops: <why> · /refresh tries
  again`, a refusal with `unsupported` or `denied` too, without `/refresh tries
  again` while an edit or a thread's title is open, where it would become the
  text or the title (M4.1e3, B12); a `retry_after` says the server asks to wait.
  `this server can't show rooms you haven't joined` shows only when nothing is
  asked: the server's frame lacks `history` or `rooms`, or it refused the room
  list.
- A read asked for again says `nothing new` when it brought no message newer
  than those held. A read that brought only an edit, a deletion, a reaction or
  an older message moved in says it too, though the pane changes (decided by the
  user, 2026-12-24: it means that no newer message came). A read that a link
  naming a message asked for or found running, and one that ends while that
  message is waited for, never says it (M3.10j1, B7).
- A link that names a message of a room not joined selects it when the page
  read has it; `that message is not loaded` is said only once a read has
  completed, so a refusal keeps its own text (M3.10j1, B5).
- Observed (aprond, 2026-12-24): it answers with the newest page for a
  room and a thread not joined, the reader is in no member list and gets
  nothing live, and an unknown `room_id` is refused with
  `Unknown room "<id>"`. The public demo (2026-12-24) answers for a room
  and a thread not joined too.
- Reading joins nothing; a message or a reaction sent there does (slice
  M3.10k1, `docs/briefs/M3.10k1.md`), and so do an edit, a deletion and a new
  thread (slice M3.10k2, `docs/briefs/M3.10k2.md`): `room_join` is sent at the
  write's turn and the write follows its answer. A join answered with something
  that is no result (§1) fails the write as `could not join #x: the server's
  answer was not understood`.
- Joining the parent before a new thread is the client's choice, not a spec
  rule: §4.2.4 asks only for a visible `parent_room_id`, and joins the creator
  to the new room alone. `/thread` from a joined thread whose parent is not
  joined sends the parent's ID with no join (docs/DESIGN.md §8.7, the
  `/thread <title>` row).
- Code: `internal/client/readroom.go`, `internal/client/joinwrite.go`.
- Tests: `TestN199_HistoryOfRoomNotJoined`,
  `TestN199_ReadRefusedOrUnanswered`,
  `TestN199_ReadRoomEditIsNotNewer`, against aprond
  `TestIntegrationReadRoom`, and in the UI `TestOpenToReadFailed`,
  `TestApronOpenTable`, `TestApronOpenWaitTable`, `TestApronOpenOrders` and
  `TestApronOpenFakeserver`. The join before a write: `TestPostJoinsFirst`,
  `TestJoinEventOrders`, `TestN199_OddJoinAnswerFailsTheWrite`,
  `TestChangeJoinsFirst`, `TestThreadJoinsFirst` and `TestJoinChangeAsks`.

### N200. What a file card shows of an upload that has `og` (§4.8.1, §4.8.4)

§4.8.4 says that without `og`, clients show a file card: `title`, with a
link to `url`. It does not say what a card shows with `og`.

- Questions (upstream):
  - Which name wins when `title` and `og.title` differ? §4.8.1 has clients
    use `og.title`; §4.8.4 names only `title`.
  - Is the `type` of `og.video` or `og.audio` the file's? §4.8.1 calls them
    "what a player loads", so a server that converts a `demo.mov` may name
    the type of its MP4.
  - Is an upload that has `og` but no `url` still pending? §4.8.4 makes one
    pending while `url` is absent, and does not mention `og` there.
- Interim (M3.12a, docs/briefs/M3.12a.md, B2 to B4): `title`, else
  `og.title`, else `file` (the card of any other embed but an `append`,
  slice M4.6a, docs/briefs/M4.6a.md, B3: `title`, else `og.title`, else the
  kind's name, so the answer on the title holds for every kind); the type of
  `og.video`, else of `og.audio`, is shown as the file's, and `og.image`'s,
  which is the preview's, never is; a file without a `url` says `uploading…`
  whatever its `og` holds.
- Cost: on a server that converts what it plays, the card names the type of
  the converted copy, not of the file that `o` lists.
- What would settle it: the spec saying what a card shows with `og` (the
  user raises it).
- Code and tests: `internal/ui/embeds.go` (`rawName`, `mediaType`, `card`,
  `otherCard`); `TestN200_CardTitle`, `TestN200_CardType`,
  `TestN200_CardPending`, `TestN200_OtherCardTitle`.

### N201. The origin of `og` media, and a relative `og.image.url` (§4.8.1, §5.5)

- Facts: §4.8.1 says "Clients SHOULD NOT load `og` media from other
  origins", and §5.5 that clients load it from no other origin. For a web
  client the origin is its page's. Neither says what it is for a client that
  is no web page, nor whether `og.image.url` is absolute.
- Question: is it the origin of the server's WebSocket address, with `https`
  for `wss` and `http` for `ws`? And is a relative URL allowed, and against
  what is it resolved? A web client's browser resolves one against its page,
  so a server tried only with that client may send one.
- Interim (M3.12b, brief B2; M3.12d): that origin, and with `ext:media`
  those that the newest `server` frame lists in `ext.media.origins`, the
  scheme, host and port once normalized. A relative URL, one without a
  scheme included, is not resolved. A card whose picture is anywhere else
  has no preview, and no failure is said. From a `ws://` server that is not
  loopback nothing is fetched at all (B3; docs/DESIGN.md §9.5).
- The extension's rule, and what is built (M3.12d): an origin is
  `scheme://host[:port]`, `https:`, or `http:` on a loopback host, and
  clients ignore other entries. We also ignore an entry with anything more
  (a path, even `/`). Entries and URLs are compared with scheme, host and
  port normalized (case, a default port, an international name in its ASCII
  form), which the extension does not say. A frame replaces the list (spec
  3.1); a picture already drawn is not removed when its address leaves it.
- Question: may a server on another machine list a loopback address, which is
  then the reader's own machine? The extension allows `http:` on a loopback
  host and does not say whose. Interim (M3.12d, brief B2): it counts only
  where the server's own address is loopback.
- Question: which entries lead to the reader's machine? `0.0.0.0` and `::`
  do when dialed, and so do the IPv4-mapped forms of those and of
  `127.0.0.0/8`, though none is loopback by DESIGN 9.5's definition, so the
  rule for a loopback host does not reach them. Interim (M3.12d, brief B2;
  from a security finding, confirmed by the user 2026-12-27): such an entry
  never counts, from any server. The machine's address on its network, and a
  name that leads to this machine, still count over `https`, and need a
  certificate valid for them (B2).
- Question: does the list outlive its connection? Spec 3.1 scopes a frame's
  replacement to "that connection", and the extension says nothing. Interim
  (M3.12d, brief B6): the last list holds through a dropped connection and
  its retries, until the next connection's first frame, so a preview asked
  for meanwhile may still go to an address that only the old one named.
- Question: does "clients MAY load" from a listed origin cover a load that
  the reader did not ask for? Neither §4.8.1 nor the extension says. Interim
  (M4.3a2, `auto_pictures = "download"`): with nobody asking, a listed
  origin is loaded from as the server's own is, but one on the reader's own
  network is not contacted and waits for `p` (the brief's B2 and B3 say what
  that network is and what is judged). The server's own scheme, host and port
  are not judged. Until slice M4.3a2 only the server's own loaded by itself.
- Read from aprond's code (`b9ca7aa`, `fileURL`), not observed: its
  `og.image.url` is its base address and a path, so absolute.
- Observed (the demo, `apron-cloudflare-demo/11`, 2026-12-27): connected to
  `server.apron.chat`, its `og.image.url` is absolute and on
  `https://media.apron.chat`. Its `server` frame lists that origin in
  `ext.media.origins`; `ext:media` says that clients may load `og` media
  from there, and only from the server's own origin without the extension.
  apron-tui reads it (M3.12d); its picture on the demo is not yet observed.
- What would settle it: the spec naming the origin for such a client, and
  saying that the URLs of `og` are absolute, or what they are relative to;
  and `ext_media.md` saying from which servers a loopback origin counts, how
  origins are compared, and whether a list holds until the next `server`
  frame (the user raises it).
- Related: N194, the same for an upload's `url`; N23, for `write_url`.
- Code and test: `target` and `NewOrigins` in `internal/safeget/safeget.go`,
  `Server.MediaOrigins` in `internal/proto/types.go`;
  `TestN201_PreviewOnlyFromTheServersOwnOrigin`,
  `TestN201_PreviewFromAListedOrigin`, and more forms in `TestCheck`,
  `TestOriginEntries` and `TestLoopbackEntries`; the capability and the
  shapes of `ext`: `TestServerMediaOrigins`; the list through frames and a
  dropped connection: `TestMediaListOfASession`. The client asks the same
  helper (`Session.HasPreview`, M3.12c1): `TestHasPreview`,
  `TestPreviewNoneTakesNoPlace`. With nobody asking: `judge` in
  `internal/safeget/network.go` (`Session.FetchByItself`),
  `TestN201_ListedAddressesLoadByThemselvesButYourOwnNetwork`,
  `TestOwnNetworkRanges`, `TestOwnNetworkJudgesWhatItDials`,
  `TestOwnNetworkNotTheServersOwn`.

### N202. An `@id` inside an escape that apron-tui draws as `␛` (§3.5.5, A.3)

§3.5.5 treats only the users in `mentions` as mentioned, and says the text
"usually" shows each one. apron-tui draws an escape sequence of a markdown
message as one `␛`, one spelled with character references too (N173), so
an `@id` inside it, such as in `x &#27;]0;@bob&#7; y`, is not shown; a
control string like that one with no terminator hides the rest of its line,
up to the next escape. The spec has no rule on escape sequences in message
text, and A.3 leaves how `text` renders to the client, so this is our choice,
not an upstream question.

- Question (ours): does an `@id` that apron-tui's own drawing hides in an
  escape count as a mention?
- Interim (fix-mention-inside-escape, the user, 2026-12-26): no, every
  hidden one, a sequence with no terminator included. The input draws it
  plain. Text drawn as written hides nothing (N75; and a message whose
  format is not `markdown`, N76, which an edit keeps, as the latest snapshot
  held has it). A command keeps every token (N167). The user confirmed that
  a message that is not `markdown` keeps every token (2026-12-26).
- Cost: another client may draw the `@id`, and that user is not pinged. One
  picked in the `@` list inside a sequence is not sent either, and the plain
  token shows it: there the interim departs from §3.5.5's "When the user
  picks someone to mention, the composer adds that user to `mentions`, and
  writes the mention in `text`" (the user, 2026-12-26).
  Accepted: when another client changes only the message's format while a
  save waits in the outbox, the mentions sent are those worked out at Enter,
  though the save goes out in the new format (`postEdit` in
  `internal/ui/edit.go`, `saveWrite.build` in `internal/client/saves.go`).
- Not covered: other text that markdown leaves out of the drawing, such as
  a link's title (`TestMarkdownOwnHiddenText`), hides no token: the `@id` in
  `[it](https://e.example/ "@bob")` is highlighted and sent, as before.
  It stays as before (the user, 2026-12-26).
- What would settle it: a user's report, or a client convention in the spec
  for escape sequences in `text`.
- Code and tests: `internal/render/escapes.go` (`EscapeRuneRanges`),
  `internal/ui/mention.go` (`sentMentions`, `mentionSpans`),
  `internal/ui/edit.go` (`editMarkdown`);
  `TestN202_HiddenMentionNotSent`, `TestN202_PickedHiddenMentionNotSent`,
  `TestN202_EditHiddenMentionNotSent`,
  `TestN202_PlainEditKeepsEveryMention`,
  `TestN202_EditFollowsFormatChange`,
  `TestN202_DeletedEditKeepsItsFormat`,
  `TestN202_SentTextDecidesMarkdown`, `TestN202_CommandKeepsEveryMention`,
  `TestN202_LinkTitleMentionSent`, `TestN202_HiddenScanLinear`,
  `TestN202_RuneRangesLinear`, `FuzzMentionHidden`.

### N203. A user's name, roles and status have no length limit (§3.3.1, §5.6)

§3.3.1 gives `name` no length, and says of a current object that "Each field
that it carries replaces the kept value". A client that keeps every name whole
lets a server grow it without bound. N139 asks the same of IDs. Found in the
fix-kept-users-byte-cap spec review, 2026-12-26.

- Question (upstream): should §3.3.1 bound the length of a name, of a role and
  of a status, and the number of roles?
- Interim (F2 of `docs/briefs/fix-kept-users-byte-cap.md`, the user,
  2026-12-26): a name is kept up to 4 096 bytes, cut at a character's start, and
  your own is told to the UI so. The screen shows at most 64 cells and 2 048
  bytes of a name.
- A role and a status (B7 of `docs/briefs/M4.4a1.md`): each is kept up to 256
  bytes, cut at a character's start, and the first 16 roles of a user that are
  not empty. So an unknown one longer than that does not show whole, as §3.3.4
  and §4.5.2 ask.
- The member list (B8 and B9 of `docs/briefs/M4.4a3.md`, 2027-01-01) shows at
  most 16 cells of a role and of an unknown status, cut with `…`. Where a row is
  too narrow the roles shrink to the first and how many more (`admin +2`), then
  go, and the status' word goes after them; with a needed ID the roles go at
  once. Nothing on screen gives the whole value yet.
- Another user's `invisible` there is a value like any unknown one, `unknown:
  invisible` with the mark `·`, though §4.5.2 says that others never see it: a
  server that sends it breaks the rule, and the client does not hide that
  (`TestMembersMarksAndWords`).
- Cost: two names that differ only after that are taken as one, and `/nick` with
  a name over 4 092 bytes is always sent (N142).
- Code: `internal/client/users.go` (`keptName`, `keptYou`),
  `internal/client/userstate.go` (`cutBytes`, `keptRoles`),
  `internal/ui/members.go` (`rosterLine`, `memberWord`). Tests:
  `TestN203_KeptNameCut`, `TestN203_YourNameIsToldCut`, `TestKeptNameCut`,
  `FuzzKeptNameCut`, `TestN203_KeptRolesAndStatusCut`,
  `TestN203_ListedRoleAndStatusCut`.

### N204. Files without an `embed_id` of their own (§4.8.1, §4.8.2)

§4.8.2 has servers with any `embed:*` capability assign an `embed_id` to each
embed; other servers keep embeds as they got them, so one may be missing.
Nothing says that an id is unique within its message. Found in the M3.12c2
spec review, 2026-12-27.

- Question (upstream): is an `embed_id` unique within its message, and what
  names an embed that has none?
- Interim (M3.12c2, docs/briefs/M3.12c2.md, Code): an open preview belongs to
  the file with its `embed_id`. Where that is missing, no string, or shared
  with another embed of the message, it belongs to the file in that place
  among the message's files. A picture you closed with `auto_pictures` (M4.3b,
  docs/briefs/M4.3b.md, B14) stays closed by its `embed_id`, whatever its
  address becomes; without one of its own, only in the same place and with the
  same address.
- Cost: when an edit moves such a file, its open preview closes, since the
  file in its place has another address; the `v` view's picture of it goes to
  the text the same way (M3.12e1), and its size and place are forgotten
  (M3.12e2). With `"show"` such a file that you closed opens by itself again
  once it has another place or address.
- Code and tests: `eachFile` in `internal/ui/previews.go`, which `filesOf`
  there and `findFile` in `internal/ui/viewpicture.go` use; `closedMark` in
  `internal/ui/autoshow.go`; `TestN204_FilesWithoutTheirOwnID`,
  `TestN204_ViewPictureFollowsThePlace`,
  `TestN204_ClosedPictureWithoutItsOwnID`.
- The files of a message you send (M4.2b2, `docs/briefs/M4.2b2.md`): in one
  with several files, an `embed_id` that is missing, or that two of the
  result's uploads share, concludes nothing about its file, nor does any
  where the result's count of uploads differs or two of them share a
  `write_url` (N18): no snapshot says that the file came or is gone, and only
  an embed known by its `embed_id` counts when the message is looked at for
  deletion, so any other keeps it (`sights` in `internal/client/followed.go`;
  `TestN204_SeveralFilesWithoutTheirOwnEmbedID`).

### N205. The `alt` and the size of `og.image` (§4.8.1)

§4.8.1 says that clients use the `og` properties, among them `image` with its
`url`, `type`, `width`, `height` and `alt`. It does not say whether a client
that shows the preview has to give its `alt`, or may trust its size. Found in
the M3.12c2 spec review, 2026-12-27.

- Question (upstream): must a client that shows `og.image` offer its `alt`,
  and where a picture can't be shown, show it instead? Are `width` and
  `height` those of the picture as stored or as shown upright, where a JPEG's
  EXIF orientation turns it?
- Interim (M3.12c2, M4.3b): the `alt` is shown nowhere, not in the loading or
  failure line either. The stated `width` and `height`, both whole numbers
  from 1 up, keep a picture's rows free with `auto_pictures = "show"`, and
  nowhere else; the picture that came decides its box. A whole number counts in
  any JSON form, `640.0` and `6.4e2` too (one with a point or an exponent up
  to 2^53); any other value states no size.
- Observed: nothing on a server. aprond's code (`uploads.Describe`, read
  2026-12-31) states the size as the file stores it, so for a JPEG turned by
  90 degrees the two are swapped.
- Cost: a reader who can't see the picture has only the file's name and
  description. For a turned picture the rows kept are of the wrong shape, and
  the messages move when it comes.
- Code and tests: `readEmbed` and `statedSize` in `internal/ui/embeds.go`,
  `keptRows` in `internal/ui/autoshow.go`; `TestN205_PreviewAltAndSizeNotUsed`
  (with `off`), `TestN205_StatedSizeKeepsRows`.

### N206. What the answer to a write means (§4.8.3)

§4.8.3: "The server answers the PUT when the write finishes", with an error
status and a plain-text reason when it refuses or fails, and "It answers any
other write with a 2xx status". It does not say what a 2xx means that comes
while the file is still being sent, how a client knows the reason for plain
text, or what a 3xx or a 101 is. Found in the M4.2a1 spec review, 2026-12-29.

- Question (upstream, clarification needed): may a server answer 2xx before
  it has the whole body, and is the upload then done? Must a reason have
  `Content-Type: text/plain`?
- Interim (M4.2a1): any 2xx is a success, whenever it comes; the rest of the
  file is then not sent, and the caller can see that from the bytes counted
  (`safeget.Progress`), which can lag for a moment after a 2xx that came for
  the whole file. A reason is kept only where the answer is
  `text/plain`, so that a proxy's HTML page is not shown as one; a server
  that gives no type loses its reason, and the number is shown alone. A 3xx
  is an error of its own and is not followed (N23); a 101 is a refusal; any
  other 1xx is passed over.
- Cost: with a broken server or proxy that answers 2xx early, the write
  counts as done though the file did not arrive. The message's next snapshot
  tells (Design §8.7, step 7), where the server sends one.
- Code: `internal/safeget/put.go` (`Put`, `write.answer`).
- Tests: `TestN206_EarlySuccess`, `TestN206_PutAnswers`,
  `TestPutRedirectNotFollowed`.

### N207. An emptied file from the draft's editor whose place is gone (D§8.3)

`docs/briefs/M4.1d2.md`, B8, says that changed text which can't go back is
what `Ctrl+Y` puts in, and that the bar says so. An emptied file is changed
text with nothing in it.

- Question (ours): does it replace what `Ctrl+Y` held, and does the bar say
  anything?
- Interim: neither. There is nothing to put in, and replacing would lose what
  was deleted before.
- Code: `internal/ui/drafteditor.go` (`editorReturned`).
- Test: `TestN207_EmptiedTextNowhereToGo`.

### N208. Who an edit's banner names (§4.4)

§4.4 says that the server keeps a message's `from` at a save, and that "a
save mentions only the users that it adds to `mentions`". The snapshot does
not say who saved it, and whose messages a client may save is open (N175).

- Question (upstream, clarification needed): where a server lets a moderator
  or a bot save another user's message, how does a client learn who added the
  mention?
- Interim (slice M4.5a, brief B12): a banner for an edit that adds you names
  the message's author, `Dee mentioned you`.
- Cost: on such a server it can name someone who did not mention you.
- Code: `bannerBody` in `internal/ui/banner.go`, `liveApply` in
  `internal/client/bell.go`.
- Test: `TestN208_EditBannerNamesTheAuthor`.

### N209. What a card says of an embed the client does not draw (§3.5.2, §4.8.1)

§3.5.2 has clients render an embed of unknown `kind` from its `og`, if it has
one, else as a labeled card: the kind name, its `title` and a link to its
`url`. §4.8 leaves `kind` a free string, and a server may store it as
received (§4.8.2).

- Question (ours), in four parts:
  - a kind such as `chat.example` can pass for the card's host, in the same
    dim style one place before it, or alone where the address has no host
    that can be read. Is such a name shown?
  - may the kind's name go where the row is short?
  - what does "from its `og`" ask of a client that fetches nothing for such a
    card?
  - a server that does not have `embed:terminal`, or that does not know
    `actions`, stores the `url` a sender gave. Does the card then show its
    host?
- Interim (slice M4.6a, docs/briefs/M4.6a.md): a card names a kind only where
  it is a plain word (ASCII letters, digits, `-` and `_`), else as `embed`,
  also as its title (B3; the planner, 2027-01-02), while the one-line labels
  keep it as sent (B14); it is the first piece to go in a short row (B7), and
  the text view still has it, with the host on rows indented 4 cells where the
  card wraps, further in than any row of the description (B11); `og.title`,
  and `og.description` or else `og.site_name`, are shown, and no media, nor a
  word that there is some (B3, B9); `terminal` and `actions` show no host,
  whatever the server's capabilities (B6).
- Cost: a card does not name a kind such as `x.poll` or one in other letters;
  the one-line labels do. Where a card shows no host, `o` shows the address.
- Code: `cardKind` and `otherCard` in `internal/ui/embeds.go`, `otherLines` and
  `fitOther` in `internal/render/card.go`.
- Tests: `TestN209_OtherCardKindAndHost`, `TestOtherCardWidthProperty`,
  `TestOtherCardSecondRow`, `TestOtherCardViewRows`,
  `TestOtherCardViewSecondRowIndent`.

### N210. A `terminal` that waits for its writer (§3.5.2, §4.8.5, §4.8.6)

§4.8.6 gives a `terminal` the live-text rules of §4.8.5: it has no `url` until
its write starts, and "until then, clients show that the embed waits for its
writer". §3.5.2 gives an embed of a kind the client does not support a plain
card.

- Question (ours): does a client that draws no terminals say that one waits?
- Interim (slice M4.6a, B8): no. The card of one that waits, and of one that
  ended with its `output` kept, has the title and the kind's name, and no
  `o: link`, as there is no address. It is a card only until terminals are
  built.
- Code: `otherCard` in `internal/ui/embeds.go`.
- Test: `TestN210_TerminalCardSaysNoState`.

## Closed

### N107. Whether coming back from the editor counts as attention — closed

The Preferences' `e` (M2.2h2) gives the terminal to an editor, and a
sign-in inside the UI (M2.3) to the sign-in. Bubble Tea's loop waits while
they run: no key, no focus report and no timer reaches the UI, so the
attended rule (DESIGN §4.5) cannot follow the user meanwhile. An editor in
a window of its own (`code -w`) may keep the user away the whole time.

- Question (ours, §4.5.3, §4.6): does the return count as input, and what
  does the client report to the server while the terminal is handed over,
  with `status {idle}` (§4.5.3) and `activity` `read_message_id` (§4.6)?
- Nothing is read by the return: the Preferences still cover the pane, so a
  room is read only after the key that closes them (N97), and after a
  sign-in only after the next key. So too after the input's editor
  (`Ctrl+X` `Ctrl+E`, `Ctrl+G`; slice M4.1d2): the pane is in view, but
  messages that came meanwhile are read at the next key. Nothing is read
  before the return either, whatever key came before the editor had the
  terminal; and a Return just after it was the editor's, and reads nothing.
- Closed, the cursor half, decided by the user, 2026-12-22 (M3.8a2, brief
  B15): the return sends no `read_message_id`.
- Closed, the idle half, decided by the user, 2026-12-22 (M3.9a, briefs B5
  and B12): no new idle report goes while the terminal is handed over, also
  by a tick, a server's event or a reconnect; a report owed from before
  still goes. The return is input: it sends `idle: false` where the server
  was told idle, and nothing elsewhere.
- Code: `internal/ui/reload.go` (`prefsEdited`), `internal/ui/drafteditor.go`
  (`editorReturned`, `strayReturn`), `internal/ui/signin.go` (`signedIn`),
  `internal/ui/unread.go` (`inView`, `attend`, `reportIdle`, `resumed`).
- Tests: `TestN107_EditorReturnIsInputButReadsNothing`,
  `TestN107_EditorReturnSendsNoCursor`, `TestN107_EditorReturnAndIdle`,
  `TestN107_DraftEditorReadsNothing`, `TestSignInReturnIsInput`.
- M4.5a (B9): the return is input for the banner too: none goes while the
  terminal is handed over, nor after the return until the next focus loss or
  `idle_after` (`TestBannerHandover`).

### N122. A failed room marked read past its tip C (§4.3.5, §4.6) — closed

In failed mode C does not move while live records apply. `/read`, or
`Mark read past them` (the key `m` before slice M4.1e3), on a failed
room's failure row sets `R` to the newest message, above C,
so the failure row lies above `R` and N120's rule no longer holds that
room. If the connection then drops and comes back without a recovery
(a room failed for size, N13, stays failed), messages sent meanwhile
are never delivered and leave no row; the next live message drawn moves
`R` across them. The same happens when a trim drops a failed room's
messages above C after `R` passed C. Before M3.x the effect is local
(no `read_message_id` is sent); after it, it would mark unseen messages
read on the server.

- Question (ours): (a) accept it and state the limit; (b) hold a failed
  room again once it reconnects or is trimmed after the mark (a
  session-side flag, or the failure row re-keyed to the new `R`); (c)
  another rule.
- Interim, decided by the user (2026-12-12, brief M2.4b's B13): (a), a
  known limit, no code change: the view's rows cannot tell a live
  message after an outage from one before it. Decide again before M3.x
  sends `read_message_id`.
- Closed, decided by the user again, 2026-12-22 (M3.8a2, brief B5): `/read` and
  `Mark read past them` are sent at once, a read by viewing is held and sent
  once the room has recovered, and after a restart the saved cursor goes once
  the room has loaded. It can cover messages of an outage that were never
  drawn; this device counts them as read already.
- Code and tests: `internal/ui/unread.go` (`heldBack`, unchanged),
  `internal/client/cursorsend.go`; `TestN122_FailedMarkedPastCNotHeld`,
  `TestN122_FailedReadSentOnRecovery`.

### N162. A thread joined while its parent is not joined (§4.2.2, §3.4, §4.2.1)

Open, interim. Not seen on a real server; found by reading.

- Facts: §4.2.1 says `joined` holds joined rooms at all depths, threads
  included, and `not_joined` only top-level rooms; a thread is a room
  with a `parent_room_id`, and the spec says a client that uses the field
  groups threads under their parent. Nothing says whether a thread can
  be joined while its parent is not, so a listing or `room_update` may
  name a joined thread whose parent is not among the joined rooms.
- Question: can it, and where does such a thread show?
- Interim answer: the session takes it as it is. A thread gets a sidebar
  row, past the room limit, only while its parent has one; a thread whose
  parent the store holds as not joined is no room a listing could have
  named as dropped (it does not read as first listed, N96). One that you
  own or watch brings its parent when the parent is joined.
- What would settle it: the spec saying whether a thread's parent must be
  joined. Clarification needed from upstream (the user raises it).
- Related: N96, N161.
- Code and tests: `internal/client/rowless.go` (`droppedPred`, `adopt`);
  `TestN162_ThreadUnderRowlessParentGetsNoRow`,
  `TestN162_OnePredicateWithFlag`.

### N163. What an id'd `retry_after` or `denied` means for a repeat request on a live connection (§1.1, §1.2)

Open, interim. Not seen on a real server; found by reading.

- Facts: §1.1 defines `data.retry_after` only as a delay in seconds
  (and the table says "rate limited"); §1.2 says a retry keeps its id,
  method and params. It says that a client does not reconnect
  automatically after `denied`, and describes both mostly for the
  connection (an error with no id) and for `auth`. Nothing says what an
  error that replies to a repeatable request on a live connection means for
  the connection and for the other requests.
- Question: does an id'd `retry_after` or `denied` to one request, such
  as the relist of one room, speak for the whole connection, or for that
  request only?
- Interim answer: for that request only. `retry_after` (code -32002, in
  `data`) gets one more try for that room after the clamped wait, with the
  same id, and no relist of any room goes out during the wait; a second one
  gives up. `denied` and `unsupported` give up and stop the relists of
  that connection, which is all they speak for: nothing else on the
  connection changes, and a post queued meanwhile is written. A code that
  carries `retry_after` outside `data` is no retry_after (§1.1 puts it in
  `data`): an error like any other. A long wait (clamped to one hour) blocks
  every relist for that long with nothing shown: the rooms that wait for
  one stay as they are until it ends.
- The member list's ask for a room not joined (slice M4.4a5): a
  `retry_after` speaks for the ask of that one room. It is held for the
  clamped wait, nothing is asked again by itself when it ends, and the same
  method for another room goes out at once. Any other error, `denied` and
  `unsupported` too, ends that ask alone (`membersReply` in
  `internal/client/members.go`; `TestMemberAskWaits`, `TestMemberAskAgain`).
- What would settle it: the spec saying whether an id'd error speaks for
  the connection. Clarification needed from upstream (the user raises it).
- Related: N62, N157, N164.
- Code and tests: `internal/client/relist.go` (`relistReply`);
  `TestN163_RetryAfterRefusesThatRequestOnly`,
  `TestN163_DeniedRelistRefusesRelistsOnly`, `TestRoomListRelistErrors`.

### N164. The `room_id` filter of `room_list`: a server that ignores it, a room the user cannot see (§4.2.1)

Open, interim. Observed on aprond (apron-server-go), read 2026-12-19; the
demo and apron-go/11 not tried.

- Facts: §4.2.1 lists `room_id?: string` ("only this room") among the
  filters, says it "overrides `parent_room_id`. Servers SHOULD support this
  filter" (in the text since before v10), and says listing never joins a
  room. `members: true` and
  `filter` combine with it. Nothing says what a server does that does not
  know the filter, or for a room the user cannot see.
- Questions: may a server ignore `room_id` and answer with more rooms? What
  does it answer for a room the user cannot see, or has not joined with
  `filter: "joined"`?
- Interim answer (docs/DESIGN.md §5.3, §6.4): the client asks for one
  dropped room with `{room_id, members: true}` and no `filter`. From the
  reply only the record whose `room_id` is the asked one counts, in
  `joined` or `not_joined`; a reply that names other rooms is never taken
  as a full listing (one Debug line per connection). A room in `joined` is
  applied as a `room_update` of that one room; one in `not_joined` or in
  neither array is no longer joined and is forgotten as a left room is (a
  `not_joined` record is stored). `invalid_params` is given up on like any
  other error: §1.1 also uses the code for a rejected value, so the room is
  not forgotten and its saved position and read cursor stay (aprond
  answers it for a room the user cannot see). A malformed reply gives up
  for that room. A Warning event says so for a
  watched or own room.
- Observe: aprond honors the filter: `room_id` lists that room (threads
  too) and answers `invalid_params` ("Unknown room") for one the user
  cannot see (`aprond/rooms.go`, `listRooms`). With `filter: "joined"` it
  would leave `not_joined` out; the client sends none, so either answer is
  read.
- Asks for a `#room_id` no list has named (slice M3.10e,
  docs/briefs/M3.10e.md): `{room_id}` alone, with no `members` or `filter`. The
  reply is read the same way, but nothing is applied: only the asked `room_id`
  in `not_joined`, and not in `joined`, counts, and a record without a valid
  `room_id` names no room. No further ask goes out until the next connection
  after `retry_after` (to an ask, or without an `id`), `unsupported`, `denied`,
  or a reply that names another room, as a server that ignores the filter would
  answer. `invalid_params` and a timeout end that one ask alone, and nothing is
  said. An answer over the read limit (N13), as such a server with very many
  rooms may send, ends the connection, and so does another frame of that size,
  as a large page of history. So the next connection asks again, and after a
  second such end in a row, with no reply to an ask in between (an error or a
  late reply is one), the session asks no more until a new sign-in from the UI
  or a restart, as each connection would end the same way (found by the slice's
  code review; the user, 2026-12-23).
- The member list's ask (slice M4.4a5, docs/briefs/M4.4a5.md):
  `{room_id, members: true}`, no `filter`, for a room not joined. Only the
  first record with that `room_id` counts, in either array, whatever other
  rooms the reply names; the store gets nothing. Test:
  `TestN164_MembersAsked`. An answer over the read limit (N13) ends the
  connection, so the ask is sent on at most two connections, each counted
  once, and has then failed; docs/DESIGN.md §4.3 says what starts the count
  anew (`TestMemberAskTooLarge`, `TestMemberAskOrders`).
- The `Enter` ask (slice M3.10j2, docs/briefs/M3.10j2.md): `{room_id}` alone
  too, on an `Enter` on a link to a room not known. The answer is read as
  above, and what it can't teach is said in the view. It asks past the stops,
  counts and length bound of the automatic asks (up to 4 096 bytes), and once
  sent they leave the ID alone on the connection; `retry_after`,
  `unsupported`, `denied` and another room named stop them
  (`TestN164_EnterAsk`). A `retry_after` also holds further `Enter` asks of
  that server back for its time. A reply to an `Enter` ask does not count as
  one between two ends on a frame over the read limit
  (`TestN164_EnterAskBetweenTooLarge`).
- What would settle it: the spec saying what a server does that ignores
  the filter. Clarification needed from upstream (the user raises it).
- Related: N62, N161, N163.
- Code and tests: `internal/client/relist.go` (`relistResult`);
  `TestN164_FilterIgnoredIsNoListing`,
  `TestN164_RoomNotNamedIsNoLongerJoined`,
  `TestRoomListInvalidParamsKeepsPositionAndCursor`,
  `TestRoomListRelistReplyTable`; the asks in
  `internal/client/askrooms.go`, `TestN164_AskStops`,
  `TestN164_AskAnswerTooLarge`, `TestAskRoomsAnswers`.

### N165. Whether a room record's `latest_log_id` covers every record sent before the reply (§4.2.1, §4.3.5)

Open, interim. Not seen on a real server; found by reading.

- Facts: §4.3.5 step 2 takes `H` from the `latest_log_id` of the newest
  room record frame. §4.2.1 and §4.2.3 do not say whether a record in a
  reply covers every message the server sent on the connection before that
  reply. A message notification sent before the reply may carry a `log_id`
  above it.
- Question: can a live record's `log_id` be above the `latest_log_id` of a
  room record that arrives after it?
- Interim answer: `H` is at least every `log_id` the client has seen for
  the room on the connection: a waiting room keeps the greatest one it
  dropped (live, or in a buffer a listing cut) and its recovery's `H`
  reaches it, so `C` never passes a record not printed (I3), and the least
  one is kept too, so a waiting room that restarts under step 1 pages
  forward from it and prints them once. A room newly tracked also takes
  the greatest `log_id` of a live record this connection counted for it
  (N91), so a rowless room that printed a live record, or a thread that
  waited for its parent's relist, recovers from at least that record. It
  is a floor on `H` applied after step 1, not part of the frame's `H`
  that step 1 compares: a store head from an earlier connection would
  hide a log that went back (N3), and a server that omits `latest_log_id`
  would look like one. A recovery whose `H` and dropped records are all
  below `C` still takes the room for another log (step 1, N3). The join of
  a room read without joining (slice M3.10h) asks the same question by the
  same test (`anotherLog`), of the records counted while it was only read
  and of the join's own frame.
- Known limit: a record printed live before a relist reply whose record
  is stale (says less than the record) leaves the position below it when
  the store dropped the room, since the store holds no head of it: the
  next run may print that record again. The same holds for a cut room
  the store dropped, adopted again with a stale record: its recovery
  takes the stale `latest_log_id` below `C` for another log (step 1), so
  `tail` prints that the history restarted and the position moves back.
  A cut room the store still holds keeps what this connection counted
  and is not restarted. It repeats, never skips.
- What would settle it: the spec saying whether a room record covers
  earlier notifications. Clarification needed from upstream (the user
  raises it).
- Related: N66, N162.
- Code and tests: `internal/client/track.go` (`trackJoined`, `noteWaitDrop`),
  `recover.go` (`anotherLog`), `readroom.go` (`endReadJoined`);
  `TestN165_ReadRoomStaleHeadAtJoin`,
  `TestN165_HeadReachesEveryRecordSeen`,
  `TestRoomListWaitingRoomPrintsNothingThenOnce`,
  `TestRoomListSeededRoomCutDropsItsBuffer`,
  `TestRoomListWatchedRowlessRoomStartsPastLiveRecords`,
  `TestRoomListWatchedHeldThreadRecoversPastLiveRecords`,
  `TestN3_WaitingRoomBelowItsPositionRestarts`,
  `TestN3_CutLiveRoomAdoptedWithStaleRecordIsNotRestarted`,
  `TestN3_CutRoomBufferedRecordStaleRecordIsNotRestarted`,
  `TestN3_WaitingRoomRestartPagesWhatItDropped`,
  `TestN3_CutRoomKeepsTipReconnectToResetLogRestarts`.

### N166. `@property` in a code span: left out for the span, or for no such user (§3.5.5, A.3)

§3.5.5's example text, "@guest_1234 can you check `@property` in
https://example.com/@bob?", gives `mentions` of `guest_1234` alone. It
doesn't say whether `@property` is left out because it is in a code span, or
because no user is called `property`.

- Question (upstream, clarification needed): does a code span or block
  hide an `@` token from the mentions?
- Interim (M3.3a1, B5, the user's OK, 2026-12-19): no. A code span or block
  is not skipped: an `@bob` there counts when `bob` is a member, and the
  input shows it.
- Cost: `` `@bob` `` in code pings bob; a client that reads the example the
  other way would not.
- What would settle it: the example naming its reason.
- Code and tests: `internal/ui/mention.go` (`scanTokens`);
  `TestN166_CodeSpanTokenCounts`.

### N167. A command's mentions for users outside the room or unknown to the client (§4.1, §3.5.5)

§4.1 says a command's mentions are its arguments (`/kick @bob`). It doesn't
say how a composer fills them for a user who is not a member of the room in
view, or one the client doesn't know. aprond's `/webhook remove @bot` acts on
the caller when no mention comes with it, so leaving a non-member out is not
harmless.

- Question (upstream, clarification needed): which tokens of a command line
  does a client list in `mentions`?
- Interim (M3.3a1, B6, the user's OK, 2026-12-19, after the spec review): a
  line sent to the server as a `command` carries every A.3 token the scan
  finds, member or not, except `@&role` (N21) and an `@` in a URL; the
  input highlights exactly those. A message keeps the room-member rule. A
  line a local row runs in the client sends none; one a local row hands to
  the server is a command and carries them.
- Cost: a command names a user who is not a member in `mentions`; a command
  notifies no one, so no one is pinged.
- What would settle it: §4.1 saying how mentions are filled for a command.
- Code and tests: `internal/ui/mention.go` (`commandMentions`,
  `mentionSpans`), `internal/ui/input.go` (`serverCommand`);
  `TestN167_CommandSendsEveryToken`,
  `TestN202_CommandKeepsEveryMention`.

### N168. A complete user object with no name: cleared, or absent (§3.3.1)

The wire README's `users` state says a complete object (a `users` entry of a
listing, `you` in an `auth` result) replaces the kept object, an empty value
is kept as a cleared field, and a sender renders field by field: the kept
object, else the `from`, and "a field the kept object holds as an empty
value is omitted, not taken from the `from`". So a kept object that has no
`name` field at all falls back to the `from`'s name; one that holds `""`
does not. `users.json` has carol listed without a name and a message whose
`from` names her `Carol`: the fixture renders `Carol`.

- Question (upstream, clarification needed): should the kept users tell a
  name that is absent from a name that is cleared?
- Answer (the user, 2026-12-20, M3.3a3 B10): yes, as §3.3.1 and the fixture
  have it. A complete object without a `name` field leaves the kept user
  with no name (absent): the pane shows the name of the `from` that a record
  carries. A name present but empty, or null (N85), cleared by a merged
  object (a `user` notification, `members[]`, a joining membership), shows
  as the user_id, never the `from`'s name, until a complete object replaces
  it. This changes N85's "a `users` object without `name` clears it": it
  now means a name cleared by `""` or null. `users.json` runs with one entry
  left out, `users.dana` (a live joiner's name is kept, N150, and an old
  user_id takes the new one's names, N87, where the fixture keeps the old
  object unchanged). Its `avatar` is not kept (`fixtureIgnoredFields`);
  its `roles` are, and are compared (slice M4.4a1).
- Cost: your own name listed without one stays cleared everywhere (your
  `YouUpdated`, the pane's names for your messages, under any of your
  IDs after a rename, N87): your outbox rows have
  no recorded object, so the user_id shows for them, and your delivered
  messages must not name you another way (interim). The people index and
  the room titles know no name for an absent user (no name is known; a
  `members[]` object is the one the complete object replaced, N136). A
  sender of a room with no member list is the exception: the people index
  takes the name their newest message records, for another user, never for
  you (N86; fix `fix/sender-name-not-counted`), and so does the list of
  those who wrote in a room (M4.4a4). The pane falls back too,
  and the status bar's typing part (M3.9b1), on the name in the latest
  `activity`'s `from`, both for other users.
- Code and tests: `internal/client/users.go` (`replace`, `keptUser.absent`,
  `namesOf`), `internal/client/names.go` (`nameOf`),
  `internal/client/typing.go` (`sendTyping`);
  `TestN168_CompleteObjectWithoutNameFallsBack`,
  `TestN168_YourAbsentNameStaysCleared`,
  `TestN168_AbsentUserHasNoPeopleName`,
  `TestN168_AbsentCarriedByRenameAndOldIDs`,
  `TestN168_MergeNamesAbsentUser`, `TestN168_TypingNameStandsIn`,
  `TestN168_QuotedAuthorAbsentName` (the quote of a linked message, M3.10m),
  `TestN168_MemberListRecordedName` (those who wrote, M4.4a4),
  `TestN168_MemberAnswerName` (the answer for a room not joined, M4.4a5),
  `TestN168_NotifySenderAbsentName` (a banner's sender, M4.5a),
  `TestN86_KeptNameBeforeRecorded` (the people index and a sender),
  `TestSessionFixtures`.

### N169. A reply to a message deleted meanwhile (§3.5.4)

§3.5.4 says `reply_to.message_id` MUST refer to an existing message other
than the message itself. A deleted message stays as a tombstone at its
`message_id` (§4.4), so it is not clear whether it counts as existing. A
reply written while its target was deleted (the target's author deleted it
while the reply was typed, or while the post waited in the outbox) may then
be sent in good faith and refused.

- Question (upstream, clarification needed): does a tombstone count as an
  existing message for `reply_to.message_id`, and what does a server answer
  to a reply whose target it does not hold?
- Interim (M3.4a1, B14, the user, 2026-12-20): the client sends the reply as
  is. The reply bar and the outbox row's quote say `message unavailable`
  for the tombstone (§3.5.4: "clients show the replying message even when
  the target is missing or deleted"). A refusal fails the row with the
  server's message, as any refused post (DESIGN §5.4), and `e` brings the
  text back as a reply to the same target. A failed upload's `Try again`
  (M4.2a9) sends the first message's `reply_to` the same way, however long
  after it, and a reply with an attached file (M4.2b1) is sent as is too.
- Cost: a refused reply costs one failed row; the text is not lost.
- What would settle it: §3.5.4 saying that a tombstone is a valid target, or
  the error a server answers with.
- Code and tests: `internal/ui/input.go` (`sendDraft`, `serverCommand`),
  `internal/ui/reply.go`, `internal/ui/upload.go` (`sendUpload`);
  `TestN169_ReplyToDeletedStillSends`,
  `TestN169_TryAgainReplyToDeletedStillSends`; `internal/ui/attach.go`
  (`postAttached`), `TestN169_AttachedReplyToDeletedStillSends`.

### N170. A folded message hides its cards, labels and "(edited)" (§3.5.2; N7)

Slice M3.4a2 folds a message whose body is over 30 lines as drawn: the pane
shows its first 10 body lines and `… N more lines · Enter`. `render.Body`
puts the embeds after the text and the `(edited)` mark on the last
line, so a folded message whose text is 10 lines or more shows neither. A
card, a shared file's (slice M3.12a) or any other embed's but an `append`'s
(slice M4.6a), is counted and hidden with all its rows, as an `append`'s
label is (M3.12a, B8; M4.6a, B10). §3.5.2 says clients MUST render an
embed (from its `og`, or a labeled fallback card), and N7's interim answer
marks an edited message in the pane. The spec does not say whether a client
may collapse a message so that its embeds are drawn only when the user asks.

- Question (ours): is a fold that hides the labels and `(edited)` until the
  user unfolds it enough, or should the marker row name them (`… 42 more
  lines, 2 embeds · Enter`, with `(edited)` kept)?
- Interim (found in the M3.4a2 spec review, 2026-12-20): hidden until the
  message is unfolded (`Unfold` in the message menu) or shown as text (`Read as
  plain text` there, or `v` where the message has no picture to show; slice
  M4.1e3), which draw it whole; the marker's count includes them. A side effect
  of counting drawn lines (the brief's B1): a 30-line message whose
  `(edited)` does not fit on its last line gets a line of its own and
  folds because it was edited.
- Cost: an embed or an edit past the tenth line is not seen until the user
  unfolds the message; the marker says lines are hidden.
- Decided by the user, 2026-12-20 (PR #488): the interim answer stands;
  the marker stays `… N more lines · Enter` and names no embeds or
  `(edited)`. It stays open only for the spec: whether an embed may be
  collapsed.
- Code and tests: `internal/ui/fold.go` (`foldBody`), DESIGN §8.5 "Long
  messages"; `TestN170_FoldHidesLabelsAndEdited`, `TestN170_CardFolds` for
  the file cards and `TestN170_OtherCardFolds` for the others.

### N171. A save of a message that was deleted meanwhile (§4.4, §4.13)

§4.13 lets a save on a tombstone bring the message back (the snapshot it
makes is newer, and the replay rule keeps the newest). An edit or a move
queued while the message was deleted, or written while it was deleted by
another connection, would undo the delete without the user having seen
the tombstone.

- Question (ours): should a client send such a save, or refuse it?
- Interim (M3.5a1, B4, the user, 2026-12-20): an edit or a move whose
  latest snapshot is a tombstone fails as `changed meanwhile` and is not
  sent, so a save never brings a deleted message back. A delete of a
  tombstone holds (step 1): nothing is sent. A delete is never `changed
  meanwhile`.
- Extended (M3.6a1, B5, the user, 2026-12-20): a reaction to a message
  that is a tombstone when checked fails `changed meanwhile` and is not
  sent (spec 4.7 hides a tombstone's reactions).
- Cost: a user who wants the message back cannot, with this client.
- Code and tests: `internal/client/saves.go` (`saveWrite.check`),
  `internal/client/reaction.go` (`reactWrite.check`);
  `TestN171_SaveOfDeletedFailsChanged`,
  `TestN171_ReactionOfDeletedFailsChanged`.
- fix-refused-actions-end: a move or a reaction that fails `changed meanwhile`
  for a tombstone ends, with a box saying `deleted meanwhile`, unless a write
  of it may have run; an edit keeps its row and holds nothing.

### N172. A top-level member of a snapshot this client does not know, in a save (§4.4, §4.13)

A save resubmits "every client field" (§4.4), and the wire fixtures show
`message_id`, `room_id`, `body` and `reply_to`. A snapshot may carry other
top-level members this client does not know. The spec does not say whether
an unknown one is a client field that a save must keep, or a server field
(as `log_id`, `from`, `prev_log_id`, `ext`) that it must leave out.

- Question (upstream, clarification needed): which unknown top-level
  members does a save send back?
- Interim (M3.5a1, B8, the user, 2026-12-20): none: a save carries
  `message_id`, `room_id`, `body` whole (its unknown members kept), a bare
  `reply_to` and `deleted: true` for a delete. Never `ext`.
- The wire fixtures' README bears on it: unknown top-level keys of
  records "must be ignored and may be dropped", and its "What a
  conforming client sends" gives a save's params as exactly `{message_id,
  room_id, body, reply_to?}`, so the interim answer is the one the
  fixtures require; the question is PROTOCOL.md's silence.
- Cost: a client field a later spec version adds at the top level is lost
  by an edit until this client knows it.
- Code and tests: `internal/client/saves.go` (`saveWrite.build`);
  `TestN172_UnknownTopLevelKeyNotSent`, `FuzzSaveBuild`.

### N173. A reference escape in code or an autolink (§3.5.2, §5.4, A.3)

§3.5.2 reads `markdown` text as CommonMark, which keeps a character
reference as written inside a code span and a code block, so
`` `&#27;[1m` `` draws `&#27;[1m` there, which is already screen-safe.
goldmark, the parser here, also keeps one as written in an autolink and a
bare URL (its linkify extension); CommonMark itself reads references in
URLs. apron-tui takes each escape sequence out of a markdown source before
it parses it, and reads control references (`&#27;`, `&#x9d;`) in that
scan wherever they are, so a sequence spelled with them draws one `␛`
there too. The spec has no rule on control characters or escape sequences
in message text (§3.5.2 and §5.4 do not cover them), and A.3 leaves how
`text` renders to the client, so this is our choice, not an upstream
question.

- Question (ours): should a sequence spelled with control references be
  taken out where markdown would keep the references as written?
- Interim (fix-charref-escape-markdown, F3, the user, 2026-12-20): yes,
  in one pass, everywhere but after a backslash (`\&#27;` keeps the
  reference as written). So `` use `&#27;]0;title&#7;` to set it `` draws
  ``use `␛` to set it``, where a CommonMark client draws the code as
  written (the web client not observed), and a bare URL or autolink
  holding `&#27;[` is no link. The exact form,
  reading references only where markdown resolves them, needs a second
  parse when a control reference is present.
- Cost: text about terminal codes written with references shows `␛`
  in code; nothing unsafe is drawn either way.
- What would settle it: a user's report that such code should read as
  written, or a client convention in the spec.
- Code and tests: `internal/render/escapes.go` (`escapeSpans`,
  `controlView`); `TestN173_ReferenceEscapeTakenOutInCode`,
  `TestMarkdownEscapeReferenceInCodeAndURLs`.
- An `@id` inside a sequence taken out is no mention: N202.

### N174. What a save sends as `body.mentions` (§4.4, §3.5.5, A.3)

A save replaces objects and arrays whole (§4.4) and "mentions only the
users that it adds to `mentions`". §3.5.5 treats only the users in
`mentions` as mentioned, and says the text "usually" shows each one, not
always; an `@&role` token lists each user with the role (A.3). The spec
does not say how an editor composes `mentions` on a save: from the new
text, or by keeping the snapshot's.

- Question (upstream, clarification needed): does a save work its
  mentions out again from the new text, or keep the snapshot's users
  (those another client listed for an `@&role`, with no token, or that
  this client's member list lacks)?
- Interim (M3.5a2, B8, the user, 2026-12-20): the mentions of the new
  text by a post's rule (`sentMentions`, M3.3a1: the members' `@id`
  tokens, not `@&`; one hidden in an escape is left out only where the
  message's format is `markdown`, N202), the list replacing the
  snapshot's; an empty list removes them.
- Cost: an edit drops snapshot mentions the text does not carry as a
  member's token, for every client; an edit that brings one back
  mentions that user again (§4.4). Keeping the snapshot's users whose
  token the edit did not remove, plus the new text's, is the other
  choice.
- Decided by the user, 2026-12-20 (PR #504): the interim answer stands;
  an edit's mentions are the new text's only, and those of the snapshot
  without a member's token in it (a role's users, people who have left)
  go. It stays open only for the spec.
- Code and tests: `internal/ui/edit.go` (`saveEdit`);
  `TestN174_EditMentionsFromNewText`.

### N175. Whose messages a client may save (§4.4)

§4.4 says how a save edits, deletes or moves a message, but not whose
messages a client may save: only the author's, or any message the server
lets the user change (a moderator's delete, say). A server refuses what it
does not allow with `denied`.

- Question (upstream, clarification needed): may a client offer a save of
  someone else's message, or only of the user's own?
- Interim (M3.5a3, B15, the user, 2026-12-20): your own messages only.
  `e` on someone else's message says `can't edit someone else's message`
  and `d` says `can't delete someone else's message`, and neither sends
  anything; any other case is left to the server's `denied` error.
- Cost: a user the server would let delete or edit others' messages (a
  moderator) cannot, with this client.
- `ext:permissions` answers it in part, where a server lists it:
  `you.ext.permissions` says whether the user may move (`move_any`) and,
  since `ce27370`, delete (`delete_any`) others' messages. Without the
  extension it has clients offer to move and delete only the user's own; our
  move of anyone's message goes past that, by the choice below. It is not
  used here yet. For edits, `ext:editors` lets the users a message mentions
  save its text where the sender shares it, and without it only the sender
  is offered an edit, as here. A moderator's edit stays open.
- Moves (M3.5a4, B2, the user, 2026-12-20): the move (the menu's `Move to
  another room…`; the key `M` went in slice M4.1e3) is offered on anyone's
  message and the server decides who may move what; its refusal (`denied`)
  ends the move, and a box says it, with nothing to retry or discard
  (fix-refused-actions-end). A move is left to the server, against the
  own-only answer for `e` and `d`.
- Code and tests: `internal/ui/edit.go` (`editRefusal`),
  `internal/ui/delete.go` (`deleteRefusal`), `internal/ui/move.go`
  (`moveRefusal`); `TestN175_OwnMessagesOnly`, `TestN175_MoveLeftToServer`.

### N176. A move the server answers and does not do (§4.4)

§4.4 says a save with a different `room_id` moves the message. A server
may answer such a save with a result and still keep the message where it
was: aprond does, for a shared-text editor (`ext:editors`) moving someone
else's message.

- Question (upstream, clarification needed): is a result for a move a
  promise that the message is in the destination, or may the server keep it
  in its room?
- Interim (M3.5a4, B9, B10, the user, 2026-12-20): the client takes the
  result as the end of the move, and looks at the room's view: when the
  message has left it within 2 s the bar says `moved to #ops`; when it is
  still there the bar warns `not moved: the server kept the message in
  #design`, for 10 s or until the next key.
- Cost: a slow snapshot (more than 2 s after the result) is warned about
  though the message moves a moment later. Only the watched room's view
  is current, so a move done after you left its room says `moved to #ops`
  unjudged: one the server kept is then not warned about (found in the
  spec review of M3.5a4).
- Evidence: read from aprond's code (`aprond/messages.go`, the save of a
  shared-text editor keeps the message's room), not observed.
- Code and tests: `internal/ui/move.go` (`movedSettle`);
  `TestN176_KeptInRoomWarns`, `TestMoveDoneAfterLeaving`.

### N177. An edit loads a message's text with its tabs and without what it can't hold (§4.4)

§4.4 has a save carry the whole `body.text`, so what `e` loads into the
input is what a changed save writes for every reader. The spec has no
say on how a client prepares the text.

- Decision (ours, the user, 2026-12-21): the load only removes, but for
  line ends: escape sequences whole, controls other than line breaks and
  tabs, bidi controls (N1), U+FEFF, the prepended concatenation marks
  (U+0600 to U+0605, U+06DD, U+070F, U+08E2 and their kind), marks past
  the limit,
  and a character that would join a cluster after it at a line's end,
  with nothing put in their place (no `␛`, no `◌`); `\r\n`, a lone `\r`,
  U+2028 and U+2029 are each one line break. A tab stays a tab and the
  input draws it to the next stop of 4 columns, counted from the start
  of the input's row (the message pane counts from its own runs, so on
  a wrapped row the two may differ). A tab typed or pasted is still one
  space (S-M11), and so is one in a save's text that `e` puts back into
  the input as a draft (a save whose message the view lacks). When the
  load differs from `body.text` in more than its line ends (the pane
  draws `\r\n`, U+2028 and U+2029 as breaks, not a lone `\r`, but the
  input shows all four, so nothing hidden is removed) the status bar
  warns once, `hidden characters removed`, unless `too long to edit here`
  or the warning that a discarded save may have been written says
  something else.
- Cost: a message with an escape sequence, or with a prepended
  concatenation mark that other clients may draw, is saved without it
  after a changed edit, for every reader; the warning says so at the
  start, in words that call it hidden.
- Code and tests: `sanitize.Load`, `internal/ui/edit.go` (`cleanLoad`,
  `startEdit`), `internal/ui/input.go` (`inputLayout`, `dimRange`);
  `TestN177_EditLoadKeepsTabsDropsEscapes`, `TestEditLoadAddsNoBaseMark`,
  `TestInputDrawsTab`, `TestInputDrawAgreesWithLayout`,
  `TestEditLoadOtherRoutes`, `TestEditLoadLineEndsNoNote`, `FuzzLoad`,
  `FuzzInputLayoutLoaded`.

### N178. The order of a reaction's result and its broadcast (§4.7)

§4.7 says a reactions request is answered with `{}` and that the set comes
back as a reactions record to the room, but not whether the record comes
before the result, and a server may log nothing for a request that
changes nothing. A client that builds the next reaction from the store
alone may build it from a set that does not hold the last one yet: 👍 and
then 🎉, sent fast, could send `["🎉"]` and remove the 👍.

- Question (upstream, clarification needed): is the record logged and
  broadcast before the result, always, and is one logged for a request that
  changes nothing?
- Interim (M3.6a1, B7, the user, 2026-12-20; the list, 2026-12-21):
  the session keeps, per message, a list of the sets my reactions wrote
  and got their result for that no reactions record has shown yet,
  oldest first. Each record of my set that comes live, from a recovery's
  buffer or with the start-up page is looked at as it is applied, in
  turn, so the list is empty once those echoes are in; the records a
  recovery or history page brings (`ApplyHistoryWith`, in
  `internal/client/recover.go` and `paging.go`) are looked at only at the
  next pick, and only the newest of them. A record equal to a
  set in the list (compared without U+FE0F) is that set's echo: it and
  the sets before it leave the list (an echo the list missed, or one for
  a request that changed nothing, goes with a later one). A record equal
  to none came from another client of mine: the list is cleared, and the
  store's set wins. For step 1 and for building the next
  reaction, my set is the newest set in the list, else the store's; a set
  written and not answered is not in it. A store set not known whole
  (N37) clears the list. The list ends with the connection. A single kept
  set could not do both: built from the record it was based on, three
  quick picks removed the middle one when the first's broadcast landed
  while the second was in flight; built from the record at the result,
  another client's change before the result was overwritten.
- Cost: a record from another client that comes while one of my sets
  waits for its echo, and equals it or an older set still waiting, is
  taken as that echo (the sets my echoes already showed have left the
  list: the re-check's case, another client's remove after my echoes, is
  read right). A set changed by another client while one of mine is in
  flight is overwritten by mine, as the server orders them; on a server
  that broadcasts before it answers, a record of another client between
  my echo and my result is overwritten in my next set. A list lasts the
  connection, one per message reacted to. A recovery page in the middle
  of a connection that brings my echoes and then another client's change
  of my set, before my next pick, can make that pick undo the other
  client's change: only the page's newest record is looked at, and when
  it equals an older set still in the list, the newer sets stay (deferred,
  not filed: it needs a recovery and another device's change in the same
  window).
- Evidence: not observed on apron-go/11 or the demo. §4.7's example and
  `protocol/tests/fixtures/wire/session/reactions.json` both put the
  broadcast before the result.
- Code and tests: `internal/client/reaction.go` (`sessionState.mySet`,
  `sessionState.foldMine`, `loop.applyReactions`, `reactWrite.replied`),
  `internal/client/live.go` (`endConnection`);
  `TestN178_ResultBeforeBroadcast`, `TestN178_ThreeQuickPicks`,
  `TestN178_RecordBeforeResult`, `TestN178_EchoOfLaterSet`,
  `TestN178_UnansweredNotMine`, `TestN178_ListYieldsToCutSet`,
  `TestN178_OtherClientAfterEchoes`.

### N179. A reaction from a set the client holds stale (§4.7)

§4.7's `reactions` request carries the user's complete new set, with no
add or remove form, and the spec gives no way to read one's own set on a
message. A client holds its set as the last reactions record it applied,
which lies at its own `log_id`: when the room's coverage has a gap
between that record and the tail (a message drawn below a gap row, a
resume that did not reach it), another client of the user's may have
changed the set inside the gap, and a reaction built from the set held
undoes that change for everyone.

- Question (upstream, clarification needed): could a reaction add or
  remove one emoji (the server applying it to the set it holds), or could
  a client read its own current set on a message?
- Proposed change (draft for upstream, not sent; the user approved the
  text 2026-12-21): an optional write precondition on `reactions`
  (§4.7), and the same on `edit` (§4.4).
  1. `base_log_id` on the request: the `log_id` of the set the client
     built from (the last reactions record of mine it holds for the
     message), or for `edit` of the snapshot edited. If the server's
     current one differs, it refuses and changes nothing; with no
     `base_log_id`, last write wins as today.
  2. The result carries the new `log_id`: `reactions` answers
     `{"log_id": ...}` instead of `{}`, `edit` `{"message_id",
     "log_id"}`, so quick writes chain without waiting for the
     broadcast.
  3. A refusal carries the current state (my set for `reactions`, the
     snapshot for `edit`) in the error's `data`, under a new error code
     the spec picks; the client rebuilds from it and asks again.
  4. Advertised in `server.capabilities` (the spec picks the form), so a
     client sends `base_log_id` only to a server that checks it; one
     that ignores the field would bring last-write-wins back silently.

  On the 9 race and stale cases met building reactions (#535):

  | # | Case | 1 alone | 1 + 2 + 3 |
  |---|---|---|---|
  | 1 | My other client changed my set; this one holds it stale | detected | fixed: rebuilt from the refusal |
  | 2 | Two quick picks; a result arrives before its broadcast | 2nd pick refused | fixed: base from the 1st result |
  | 3 | Another client's record lands between my write and its result | detected | fixed |
  | 4 | Another client's change taken as my echo | gone (no echo matching) | gone |
  | 5 | My echoes in a recovery page seen only at the next pick | gone | gone |
  | 6 | My set dropped from the client's store, read as held | detected | fixed |
  | 7 | A message below a gap row, built from a stale set | detected | fixed |
  | 8 | My set not held at all (past the client's limits) | still can't build | fixed: built from the refusal |
  | 9 | A reaction queued offline, sent after other changes | detected | fixed |

  The base alone detects all 9; with the result and the refusal all 9
  fix themselves. Not races, unchanged: a deleted message, a server
  without `reactions`; a retry after a reconnect is already safe
  through the request `id`. The client would lose its list of sets
  sent, the "set cut" refusals and the stale-set bugs filed in
  BACKLOG: the server holds the true set, the client only rebuilds it.
- Interim (the user, 2026-12-21, fix-reaction-gap-stale-set): a reaction
  whose set may be behind is refused and says why: where history can be
  loaded (the server lists `history`, the room is tracked and has a
  segment), my set is behind when its position (the greatest of the
  `message_id`, the `log_id` of my set's record in this room and the
  room's floor) lies below the tip segment, or my record lies in another
  room and is not empty. A set one of my reactions wrote and got its
  result for (N178) is current. Elsewhere it is built from the set as
  held, as before (M3.6a1); a set the store knows it lacks fails
  `SetCut` (N37).
- Cost: without `history`, or in a room not tracked or with no segment, a
  reaction can still undo another client's change. A set below the floor
  is not behind for that, since nothing can load it. A message moved away
  and back may carry a change made in the other room that no record here
  shows. A message moved to a room still recovering is judged by the
  segments that room has then. A refusal may be for a set that is current.
  Loading the history lifts it, except at the memory limit, where nothing
  older loads, and for a moved message.
- Decided (the user, 2026-12-21), each kept as built:
  - A message moved with my set held, not empty, from its old room is
    refused whatever its new room has loaded, until the old room's later
    history shows my set empty or a new record of my set arrives. That can
    be for good: the old room was left, or the new room's floor passed the
    move's record of my set. Decided: keep refusing.
  - A message whose `message_id`, or my record's `log_id`, is one below the
    tip segment's start is refused, though a change of my set can only lie
    above it, in the segment. Decided: leave it refused.
  - A reaction that fails `SetBehind` holds what was sent after it in the
    room, as any failed entry does (D§5.4, "Order"), until `d`, or a retry
    once the history is loaded. Decided: yes, the queue rule stays.
- Evidence: found by reading the code in the M3.6a1 spec review
  (finding F1 c), 2026-12-20, and for one device (an old message drawn for
  its edit) for the fix's brief, 2026-12-21; not observed on apron-go/11 or
  the demo. The refusal can't be shown by the hand check against a local
  aprond: any move to such a message loads its history first.
- Code and tests: `internal/store/reactions.go` (`SetBehind`),
  `internal/client/reaction.go` (`behind`, `check`, `MySet.Behind`),
  `internal/ui/react.go` (`reactRefusal`);
  `TestN179_ReactionOnOldEditedMessage`, `TestN179_ReactionAboveGap`,
  `TestN179_SetBehind`, `TestN179_SetBehindAfterTrim`,
  `TestN179_ReactionBehindFails`, `TestN179_ReactionWrittenThenBehind`,
  `TestN179_LiveRecordLiftsBehind`, `TestN179_ListedSetNotBehind`,
  `TestN179_HeldSetSentWithoutHistory`, `TestN179_UnheldMessageBehind`,
  `TestN179_BehindHoldsNothing`, `TestN179_RoomViewRowSaysBehind`,
  `TestN179_ReactRefusedBehind`,
  `TestN179_ReactFailedBehindGolden`.
- Changed by fix-refused-actions-end (the user, 2026-12-30): a reaction that
  fails `SetBehind` and did not run ends with a box and holds nothing. The
  decision above that it holds what was sent after it now covers only one that
  may have run.

### N180. The reaction picker on a short pane, and the keys that still work in it (D§8.6)

The brief (M3.6a2, B5) says every key but `1`–`5` and Esc does nothing in
the REACT mode, and the mockup draws the box at 44 and 72 columns, 19 rows.
Three cases it does not settle.

- Question (ours): (a) does Ctrl+C still quit and Ctrl+L still redraw in the
  mode, as in the other overlays; (b) what does the picker draw where the
  pane has under four rows (the box takes three, and the pane keeps at
  least one, C16); (c) how is the recent line drawn where it is wider than
  the box: it takes 29 cells, and 2 more for each marked emoji, and the
  box has 28 inside at the least width, 30?
- Decision (ours, the user, 2026-12-21): the interim answers of M3.6a2,
  kept as built. (a) Yes: the quit and the redraw are the keys that work
  anywhere, kept so that a picker never traps a user; the quit asks first
  with posts unsent, as elsewhere. (b) No box is drawn and the pane keeps its
  rows; the mode, its badge and its keys work, and the hint says them.
  (c) Its spaces go, only as far as needed: one space between the emojis,
  then none after the digits (`1👍 2❤️`), then none at all, which only five
  marked ones at 30 or 31 columns need (`1[👍]2[❤️]`); every emoji a digit
  picks is drawn.
- Cost: on a pane under four rows (a terminal of 4 or 5 rows, or a few
  more with a tall draft or a reply bar) the picker is invisible; the mode
  and its hint show. A narrow line is harder to read.
- Code and tests: `internal/ui/react.go` (`reactKey`, `reactRows`,
  `reactLine`); `TestN180_QuitAndRedrawWorkInReact`,
  `TestN180_ShortPaneNoBox`, `TestN180_NarrowRecentLine`.
- The `:` search (M3.6a3, brief B9, decided by the user, 2026-12-21): the
  box is taller, and what gives way on a short pane is the list, then the
  recent line, then the search itself. The pane keeps at least one row,
  the message's. On the recent line: 6 rows or more, and 5, the recent
  line and a dim ` : search` row; 4, the recent line only, `:` refused;
  under 4, no box, `:` refused. Searching: 6 or more, the dim recent
  line, the query and 1 to 8 rows, as many as fit, scrolled to keep the
  `▶` in view; 5, the query and one row; under 5, no box. The refusal is
  `no room to search here`. A pane that shrinks under 5 rows while
  searching keeps the query: typing, `Backspace` and Esc work, and Enter
  picks nothing and says the same words. Code and tests:
  `internal/ui/react.go` (`reactRows`, `reactShown`);
  `TestN180_SearchRows`, `TestN180_SearchShrinks`.
- A joined emoji or a flag newer than gemoji 4.1.0, such as 🐦‍🔥, on the
  message (M3.6a3, brief B5; decided by the user, 2026-12-21): the search
  draws it in quotes, as it does odd text, since the client can't tell it
  from a join that some terminals draw as its first emoji alone. It can
  still be picked, and is sent as it is. Code: `oneEmoji` in
  `internal/ui/react.go`; test `TestN180_NewerJoinsQuoted`.

### N181. `activity` from a server that does not list it (§4, §4.6)

Open, interim. Not seen on a real server; found by reading.

- Facts: §4 says `server.capabilities` lists the optional features of the
  server, and gives "no typing or read indicators" as the fallback without
  `activity`. §4.6 defines the notification in that capability's section.
  Nothing says what a client does with one from a server that does not
  list it.
- Question: is it applied, or ignored?
- Interim; the user's choice, 2026-12-22 (M3.8a1, brief B10): ignored, as
  a `room_update` from a server without `rooms` (N161).
- What would settle it: the spec saying whether a notification of a
  capability can come from a server that does not list it. Clarification
  needed from upstream (the user raises it).
- Related: N161, N14.
- Code and test: `activity` in `internal/client/cursor.go`;
  `TestN181_ActivityWithoutCapabilityIgnored`. Its `typing` is ignored
  with it, and the typists kept go when a server frame no longer lists
  `activity` (slice M3.9b1: `TestTypingIgnored`, `TestTypingForgotten`).

### N182. A read cursor for a room the user has not joined (§3.4, §4.2.1, §4.6)

- Facts: §4.6 says a server sends the kept `read_message_id` to the
  connections of the user "after those connections list the room", and a
  listing names rooms not joined too (`not_joined`, §4.2.1). §3.4 says a
  connection receives the deliveries of the rooms its user joined. So a
  cursor for a room not joined may come, and nothing says what it is for.
- Question: does a client keep it, for when the user joins the room, or
  ignore it?
- Interim; the user's choice, 2026-12-22 (M3.8a1, brief B10): ignored on a
  server with `rooms`; without it every room held counts (§3.4). A room
  joined while apron-tui runs starts at a cursor that comes after the
  join, else at 0 (all of it unread, N96), even if one came before it.
- Read from aprond's code (`aprond/rooms.go`, apron-server-go `b9ca7aa`),
  not observed: it takes and sends the user's own cursor for a visible
  room not joined ("still syncs across their own connections").
- Related: N14, N96.
- Code and test: `activity` in `internal/client/cursor.go`;
  `TestN182_ServerCursorOfRoomNotJoinedIgnored`. `typing` is taken for the
  same rooms (`takesActivity`, slice M3.9b1: `TestTypingIgnored`).

### N183. A read cursor with no `from` (§4.6)

- Facts: §4's frame patterns give an activity as "`from` and changes to
  the transient state of the user", and the broadcast in §4.6's example
  has `from`. Nothing says whose the cursor is when it is missing: a
  server that sends cursors only to "the user's own connections" (§4.6)
  could leave it out.
- Question: is a cursor without `from` the user's own?
- Interim; the user's choice, 2026-12-22 (M3.8a1, brief B6): it is
  ignored, and so is one whose `from` has no `user_id`. Taking another
  user's as yours would mark messages read that you have not seen;
  ignoring yours only leaves them unread.
- Observed: aprond sends `from` (N14).
- Related: N14, N70.
- Code and test: `activity` in `internal/client/cursor.go`;
  `TestN183_ServerCursorWithoutFromIgnored`. A `typing` without `from` or
  `user_id` names nobody and is ignored (slice M3.9b1:
  `TestTypingIgnored`).

### N184. A read cursor that names no message the room holds (§4.6)

- Facts: §4.6 says the user read the room "up to and including this
  message", that clients only move the cursor forward, and that servers
  MAY ignore one that moves back. A client often does not hold the message
  (a page not loaded, a message moved away, §4.4), and a cursor may come
  before the message it names. Nothing says what a client does with an id
  past the newest message it knows, nor that a server checks the id.
- Question: is such a cursor taken as it is, held until the message comes,
  or cut to the newest message known?
- Interim; the user's choice, 2026-12-22 (M3.8a1, brief B9): it is taken
  and saved as it is, one past the newest message included. A later
  message at or below it is read; a missed one rings nothing, and a live
  one rings as always.
- The consequence: from a broken server, or one that does not check what
  your other client sent, every later message up to that id counts as
  read on this device, though live ones still ring (heard with `bell` in
  `notify`; the default status record counts only unread messages, so it
  shows nothing for them). After a restart too: what came while apron-tui
  was closed counts as read by the saved cursor; a message that comes live
  then counts as unread until the server sends the cursor again, as one
  that keeps it does after the listing.
- An old log's cursor that comes after the listing that shows the restart
  of a thread not opened (N3) can't be told from the new log's, and is
  kept too, with the same consequence.
- Read from aprond's code (`aprond/rooms.go`, apron-server-go `b9ca7aa`),
  not observed: it refuses a cursor that names no message of the room
  (`invalid_params`).
- Related: N3, N14, N96, N140.
- Code and test: `serverRead` in `internal/client/cursor.go`, `settle` in
  `internal/client/unread.go`;
  `TestN184_ServerCursorOfUnknownMessageTaken`.

### N9. `client_id` for a client without a metadata document (§4.12.2, §4.12.3) — closed

Asked whether any string is acceptable as `client_id`, and whether the sign-in
page shows it.

- Answer, from the spec: §4.12.2 says clients add "their own `client_id`, such
  as their app ID" (the example in §4.10.1 is `com.example.myapp`). §4.12.3
  says the server SHOULD accept any `client_id`, and that the page "shows the
  server and the host or scheme of `redirect_uri`", not the `client_id`. For a
  loopback redirect that is `127.0.0.1`.
- Outcome (owner's decision 11): `client_id` is `io.github.laraande.apron-tui`,
  stable once released. `agent` stays `apron-tui/<ver>`. Nothing in the design
  relies on what the page shows. Design §7.3.

### N14. The shape of the user's own kept read cursor (§4.6) — closed

Asked which frame carries the kept `read_message_id` that servers "send to the
connections of the user after those connections list the room".

- Answer, from the spec: §4.6 defines one frame from server to client that
  carries `read_message_id`, the `activity` notification, and its example has
  `room_id` and `from`. No other frame has the field.
- Outcome: take `read_message_id` from an `activity` frame whose
  `from.user_id` is the user's own; keep the greater of it and the local
  cursor. Ignore the cursors of other users (the client shows no read
  receipts; ext_settings `read_receipts`). To be confirmed against apron-go/11
  in M3. Design §4.5.
- Observed (slice M3.8a1, `TestIntegrationReadCursor`, aprond of a local
  apron-server-go checkout, 2026-12-22): `{"method":"activity","params":
  {"from":{"user_id":"admin","name":"Admin"},"read_message_id":
  "1797956295949","room_id":"general"}}`: relayed live to the account's
  other connection, and sent after the listing of a reconnect and of a new
  session. It is the form above. aprond relays it to every member of the
  room, which §4.6 allows.

### N16. `iss` in the redirect (§4.12.1, §4.12.3) — closed

Asked whether a client that redeems on the connection should compare `iss`
with `external.issuer` or the server's origin.

- Answer, from the spec: it need not. §4.12.1 says "Clients that redeem on
  the connection need not read" `issuer`, and the `resource` binding (§4.12.2,
  §4.12.4) covers a mix-up.
- Outcome: the client checks anyway, as the security review (L2) asks and RFC
  9207 describes: when the redirect carries `iss`, it must be the same origin
  as `external.issuer`, or as the server's origin when `issuer` is absent
  (§4.12.1 "Without it ... the issuer is its origin"). On a mismatch nothing
  is redeemed. If a conforming server turns out to send another `iss`, this
  entry reopens. Design §7.3 step 8. How it compares, and a redirect
  without `iss`: N50.

### N132. The saved cursors of a user_id the UI has not copied yet (D§5.7 step 1; N70) — closed

The session takes the cursors of its current user_id at each settle
(`Config.SavedReads`). The same account under a new user_id (N70) has none
saved until the UI copies the old one's (`loadState`, on the UI's
goroutine, when it handles the sign-in), which may come after the session's
first recovery settles; an instance that saves nothing never copies them.
Its rooms then start at their newest message, as before the fix, and the
messages from between runs show no mark. Found in the fix-closed-app-unread
code review, 2026-12-13.

- Question (ours): (a) accept it, a new user_id is rare; (b) the session
  waits for the UI's copy, or asks the old user_id's cursors too.
- Interim (a), the simplest. The brief says to stop if N70 seems to need the
  old user_id's cursors at settle; this takes no cursors from it.
- Code: `internal/client/unread.go` (`savedStart`), `internal/ui/state.go`
  (`loadState`).
- Closed by D-M1 of the M2 design review (decision 1, 2026-12-16): the
  session owns the saved positions and copies the old user_id's entry
  before it tells the change, so the rooms of the new user_id settle from
  the copied cursors. No interim answer is left. Code:
  `internal/client/saved.go` (`copySaved`), `internal/client/identity.go`.
- Tests: `TestN70_SameAccountCopiesSavedReads` (the old
  `TestN132_NewUserIDHasNoSavedCursorsYet` became
  `TestSavedReadsOfAnotherUserIDNotTaken`, under N96).
