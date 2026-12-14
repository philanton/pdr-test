# Git and release workflow

This standard defines how changes must move from development through staging to production. Project implementations must provide the automated checks, candidate publication, release finalization, and deployment reconciliation specified here, while preserving the required manual reviews and approvals.

The [Layer 3 release process](https://github.com/layer-3/release-process/blob/master/README.md) is the reference. The decisions here take precedence, including using `main` for development, staging urgent patches, and building each candidate once. GitHub Deployments is outside this workflow.

## Reusable guidance

This section contains the branch, versioning, and promotion rules that can move to a shared repository when a second project needs them. Project-specific ownership and examples are collected under [pdr-test responsibilities and walkthroughs](#pdr-test-responsibilities-and-walkthroughs).

### Branches and routine changes

| Branch | Purpose and base | PR destination |
| --- | --- | --- |
| `main` | Long-lived development and integration branch. | Routine work lands here. |
| `stable` | Long-lived normal release target, containing accepted release source. It can be ahead of the running production version. | Approved `release/vX.Y.Z` branches normally merge here. |
| `feat/<description>` | Short-lived feature branch from `main`. | `main` |
| `fix/<description>` | Short-lived fix branch from `main`, or from a release branch for a candidate fix. | Its base branch |
| `release/vX.Y.Z` | Short-lived release preparation branch: from `main` for planned releases; from `stable` for urgent patches only when it matches production. | `stable`, except for the production-divergence procedure below |

There is no separate `hotfix/*` branch type. Production hotfixes use the urgent patch procedure with a `release/vX.Y.Z` branch.

Create a feature or fix branch, make focused commits, and open a PR into its base. Reviewers check behavior, tests, and documentation. Every PR requires passing **formatting/lint**, **tests**, and **build** checks before merge, including release PRs and PRs that bring fixes forward. Project implementations must enforce these check categories as required PR checks; workflow names are project-specific.

Use GitHub's **Merge pull request** merge-commit method to preserve release ancestry. Clean up work-in-progress commits before final candidate testing. Restrict release branches to release preparation and necessary fixes; keep unrelated development on `main`. Any later source change requires a new candidate, staging test, and approval. Bring release-only fixes back into `main` through a PR, normally by merging `stable` into `main` after release. Do this even if production promotion is delayed.

### Versions and immutable tags

Use [Semantic Versioning](https://semver.org/): `MAJOR.MINOR.PATCH`, with `v` as the Git/image tag prefix. Declare the public compatibility contract in project documentation before promising compatibility.

| Change | Version example |
| --- | --- |
| Backward-compatible bug fix | `v1.2.3` → `v1.2.4` |
| Backward-compatible feature or API deprecation | `v1.2.3` → `v1.3.0` |
| Incompatible public API change | `v1.2.3` → `v2.0.0` |

A minor bump resets patch to zero; a major bump resets minor and patch to zero. Urgency does not justify hiding a breaking change in a patch.

`0.x` means initial development without a stable public API. Our convention is a patch bump for compatible fixes and a minor bump for features or breaking changes, with breaking changes called out in release notes. Move to `1.0.0` when declaring the stable public contract; subsequent incompatible changes require a major bump.

Choose an unused final version before branching. `release/v1.3.0` determines final tag `v1.3.0`; candidates are `v1.3.0-rc.0`, `v1.3.0-rc.1`, and so on. RCs precede the final version. Never move, overwrite, or reuse existing Git or image version tags, including after rollback. Corrections receive a new version.

### Candidate CI: one push, one candidate

A push to `release/*` triggers candidate CI. The same workflow run must:

1. Validate the branch version and run formatting/lint, tests, and build checks against the exact pushed source SHA.
2. Build and publish the candidate image once, obtaining its immutable registry digest.
3. Allocate the next RC number for that release version, starting at zero, and create the RC Git tag on that source SHA. Point the matching RC image tag at the published digest.
4. Persist a candidate record linking branch version, RC tag, full source SHA, image repository and digest, and CI run/check results.

Candidate creation is idempotent for `(release version, source SHA)`: retries and concurrent runs reuse the same RC and published digest. Reserve the identity consistently and recover partial publication from the persisted record; do not allocate another RC or rebuild an already published image on retry. A genuinely new source commit gets the next RC. An incomplete or failed run is not eligible for approval until all required results and records are complete. No workflow is triggered by pushing an RC or final tag; tags identify artifacts and do not initiate builds.

### Staging and approval

A separate deployment repository holds staging and production configuration read by Argo CD. It records desired state and configuration history; its name, structure, and implementation are outside this document.

After candidate CI succeeds, the operator proposes a staging configuration change in that repository using the exact candidate image reference `image@sha256:<digest>`. Validate the configuration, review and merge it, then let Argo CD reconcile staging. A candidate push alone does not change an environment.

Verify that staging actually runs that digest and that Argo CD has applied the intended configuration commit. Run smoke, integration, and release-specific acceptance checks. Record the staging configuration commit, test results, and **manual sign-off** alongside the candidate identity in the release PR. Sign-off must name the approved source SHA and digest. It is required before merging the release PR into `stable`, including urgent patches. Changes to candidate source or relevant configuration invalidate the previous approval and require validation and sign-off again.

### Normal finalization and production promotion

1. **Required pre-merge check + manual merge:** Confirm the release PR's required checks, review, and staging sign-off are complete, and its head is the approved candidate SHA. Before merging, compute the proposed merge result against the current `stable` head and compare its complete source tree with the exact source tree that produced the approved staging image. The trees must match; the commit SHAs do not have to. Record the checked `stable` head and release head, and only merge while that result is current. If `stable` moves, re-run the check against its new head. If the trees differ, block the merge, update the release branch, build a new RC, and stage and approve its digest before checking again. Merge into `stable` with a merge commit only after this gate passes.
2. **Automated post-merge backstop:** Verify the release branch version, approved candidate record, and merged source before creating final tags. The release parent must be the approved SHA, and the resulting merge commit's complete source tree must equal the exact source tree that produced the approved staging image. The merge commit SHA may differ; record it alongside the candidate SHA. If verification fails, stop final tagging and production promotion. Inspect the mismatch and correct `stable` through a new reviewed PR with the required checks; the already-merged release PR cannot be retried. Prepare a new candidate from the corrected source, stage its exact digest, and obtain new approval before resuming finalization and promotion. Verify that the source to be tagged matches that newly approved candidate's tree. Never move an existing tag or promote an untested digest.
3. **Automated after verification:** Create the final Git tag `vX.Y.Z`, derived from `release/vX.Y.Z`, on the verified `stable` merge commit. Point final image tag `vX.Y.Z` at the approved candidate's existing digest. Record the final tag, merge SHA, candidate SHA, and digest together. Retrying finalization may accept existing matching tags, but must stop on a mismatch. Never rebuild for production.
4. **Manual:** Propose production configuration in the deployment repository pinned to the approved digest. Include the candidate approval, final tag, source mapping, and previous known-good production configuration commit and digest. Validate the production configuration and review it before merge. A final tag or merge to `stable` alone does not deploy anything.
5. **Argo CD:** Reconcile the merged production configuration. The operator verifies synchronization, runtime digest, and application health and records the applied configuration commit and outcome. A release is deployed only once this verification succeeds.
6. **Manual:** Publish the GitHub Release using the existing final tag, and bring release-only fixes forward into `main` by PR. Release publication records the release; it does not trigger deployment.

For either environment, identify what is running by the applied deployment configuration commit plus observed runtime digest, then resolve that digest through the candidate record to the full source SHA and RC/final tags. Branch tips or mutable environment tags are insufficient proof of deployment.

### Urgent patches and production divergence

First inspect production's applied configuration and runtime digest and find the source commit that built it. When `stable` matches that production source, create `release/vX.Y.Z` from `stable` using a new patch version. Matching means its complete source tree equals the running image's recorded build source, allowing for the verified merge commit's different SHA. Limit changes to the urgent fix. Run the same candidate CI, staging validation, manual sign-off, merge verification, final tagging, and digest promotion as a normal release. Urgent patches do not skip RCs or staging. Bring the fix into `main` through a PR.

**Rare exception: `stable` is ahead of production, or production was rolled back.** Do not include unreleased or rolled-back changes just to patch production:

1. **Manual:** Branch `release/vX.Y.Z` from the recorded source commit that built the image actually running in production. If a final tag points at an equivalent merge commit, use the candidate's recorded build source SHA. Choose a new, unused patch version that cannot collide with an already released version; for example, after rolling back `v1.2.4` to `v1.2.3`, use `v1.2.5` for a compatible fix.
2. Make the minimal fix and run the same candidate CI. Stage the exact digest and obtain manual approval of the source SHA, digest, and configuration, with the same PR check and review requirements. Record the exception and approval in a release PR, but do not merge it into `stable` to finalize this patch.
3. **Manual finalization:** Verify the tested commit is still the approved candidate SHA. Create final Git tag `vX.Y.Z` directly on that tested commit, and point the final image tag at its existing approved digest. Never tag a merge into `stable` for this exception. Record the mapping and promote the same digest through validated production configuration as above. No production rebuild and no moving existing tags.
4. **Manual:** Publish the GitHub Release. Bring the fix forward into both `stable` and `main` through reviewed PRs, adapting it to their newer source if necessary and running required checks. These integration merges do not retag the patch or automatically promote their source to production. Any future release of their changed source needs its own candidate and approval.

### Rollback

The operator selects the previous known-good deployment configuration in Git, including its image digest and compatible configuration. Revert the failed promotion in the deployment repository, or commit a restoration of that known-good configuration when later changes make a straight revert inappropriate. Validate and review the restoration, merge it, and let Argo CD reconcile production. Verify runtime digest and health, and record the rollback configuration commit and outcome.

A durable rollback changes the desired image digest and compatible configuration in Git. Direct cluster edits can be overwritten on a later Argo CD sync; automatic correction of live drift depends on [self-heal](https://argo-cd.readthedocs.io/en/stable/user-guide/auto_sync/#automatic-self-healing). Keep final tags and source history intact, and record that `stable` may now be ahead of production. Use the divergence procedure for a subsequent urgent patch. Confirm data/schema compatibility before promotion and rollback; restoring an image/configuration does not reverse destructive data migrations. If the previous configuration cannot safely run with current data, stop and prepare a compatible recovery rather than blindly reverting.

## pdr-test responsibilities and walkthroughs

For `pdr-test`, `main` is development and `stable` is the normal release target.

Contributors prepare changes and PRs; reviewers approve source and configuration changes. The release operator selects versions, manages staging and production configuration PRs, and records verification. A human reviewer provides staging sign-off before the release merges into `stable`. **The release operator manually publishes the GitHub Release**: select the existing final tag, enter the title and release notes (including breaking changes and the source/digest mapping), and publish. Do not create a new tag from the Release form.

### Manual and automated responsibilities

| Activity | Required execution |
| --- | --- |
| Select version/base, prepare changes, open and review PRs | Manual |
| Required PR formatting/lint, tests, build | Automated CI, enforced as required PR checks |
| Release-branch candidate checks, image publication, RC allocation and candidate record | Automated single push-triggered CI run with idempotent retries |
| Propose staging/production configuration and validate it | Manual configuration PRs with automated configuration validation |
| Test staging, sign off, merge approved release PR | Manual, with a required pre-merge tree check against the current `stable` head |
| Verify proposed merge source | Automated required pre-merge gate; re-run whenever `stable` moves |
| Verify normal merge source and create final Git/image tags | Automated post-merge backstop, then tagging after candidate and approval verification |
| Finalize the production-divergence exception | Manual, on the tested commit |
| Apply merged environment configuration | Argo CD reconciliation; operator verifies the result |
| Publish GitHub Release, bring fixes forward, initiate rollback | Manual |

### Normal release walkthrough

The walkthroughs use illustrative versions, source commits, and image digests.

1. **Manual:** After feature PRs have passed formatting/lint, tests, build, and review into `main`, choose `v0.2.0` for the next development feature release. Create and push `release/v0.2.0` from `main`, and open its PR into `stable`.
2. **Automated candidate CI:** For source commit `A`, run the checks, build/publish once, create `v0.2.0-rc.0`, and record digest `D` with `A`. A retry of `A` reuses that candidate. A fix commit `B` instead produces `rc.1` and digest `E`.
3. **Manual + Argo CD:** Update staging configuration to digest `E`, validate/review/merge it, and verify staging is running `E`. Test and record sign-off for `B`, `E`, and the staging configuration commit in the release PR.
4. **Pre-merge gate + manual merge + automated finalization:** Compare the proposed merge result against the current `stable` head with the exact source tree of `B`. Require equal trees, re-run if `stable` moves, and resolve any difference through a new RC and staging approval before merging. Merge the approved PR into `stable`. As a backstop, verify merge commit `M` has the same source tree as `B` and the approved release parent; on failure, stop and follow the reviewed correction and new-candidate recovery procedure above. On success, create Git tag `v0.2.0` on `M` and image tag `v0.2.0` pointing to `E`. Do not build again.
5. **Manual + Argo CD:** Validate/review/merge production configuration pinned to `E`. Verify the applied configuration commit, runtime digest, and health. The release operator publishes the GitHub Release for the existing `v0.2.0` tag. Merge `stable` back into `main` by checked, reviewed PR to preserve release fixes.

### Urgent patch walkthrough

1. **Manual:** Production is running digest `P` from `v0.2.0`. Confirm `stable` matches that release source and create `release/v0.2.1` from `stable`. Commit the minimal production fix as `F` and open a PR into `stable`.
2. **Automated candidate CI:** The push checks `F`, builds/publishes digest `Q`, creates `v0.2.1-rc.0`, and records the source/digest mapping in the same run.
3. **Manual + Argo CD:** Validate/review/merge staging configuration pinned to `Q`, confirm the running digest, test the fix and regressions, and record manual sign-off for `F` and `Q` before merging the release PR.
4. **Pre-merge gate + manual merge + automated finalization:** Require the proposed merge result against the current `stable` head to have the same source tree as `F`; re-run if `stable` moves, and resolve differences through a new RC and staging approval before merging. Merge into `stable` and verify the merged source tree equals `F` as a backstop. On failure, stop and follow the reviewed correction and new-candidate recovery procedure above. After verification, create final Git tag `v0.2.1` on that merge, and point final image tag `v0.2.1` at existing digest `Q`. Validate/review/merge production configuration using `Q`; verify reconciliation and health. The release operator publishes the GitHub Release. Bring the fix into `main` by checked, reviewed PR.
5. **Manual recovery if needed:** Restore the previous known-good production configuration containing `P` in Git and verify Argo CD's rollback. Keep `v0.2.1` intact. If another urgent fix is needed while `stable` contains the failed release, use the divergence procedure: branch from `P`'s build source, select unused `v0.2.2`, stage and approve its candidate, manually tag that tested commit, promote its digest, then bring its fix forward into `stable` and `main`.
