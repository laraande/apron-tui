# Nits: chore/slice-build-hc-evidence

- 1 fixed [state-set-on-pass-misses-new-pass]: a validation that passed only by its expected-to-fail items didn't count as passed for the quote-error diagnosis
- 2 fixed [id-trimmed-one-side-only]: a builder's expected-to-fail id was trimmed for the list but not for its question or the validator's match
- 3 dropped [error-names-one-cause-of-several]: two `me email` lines with one address blame aprond's 30 s limit, though a second `me` line of any kind is refused at run time
- 4 fixed [proposal-names-one-caller-of-shared-step]: the scenario-path line for a hand-check item went into slice-brief only, not fix-brief, which writes `hc` items too
- 5 fixed [exception-not-named-with-rule]: the no-test exception for an hc-only evidence fix wasn't named in CHAIN.md's triage paragraph or the script's comment
- 6 fixed [skill-template-hard-codes-one-case]: the fixer prompt named no fixup target for a scenario already on main
- 7 dropped [rule-held-only-by-prompt]: the proof check takes any `handcheck/*.hc` path, not that the fixup changed it, nor the check's label the prompt asks for
