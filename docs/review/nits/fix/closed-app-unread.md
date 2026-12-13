# Nits: fix/closed-app-unread

- 1 fixed [variadic-fields-implicit-key]: newRead found `saved` by matching any value in its variadic list equal to "saved"
- 2 fixed [regression-test-comment-names-case]: TestN96_SavedReadThreadOpened's comment named a was-direct room its body never built
- 3 fixed [second-constructor-path-untested]: uiAccounts.connect sets SavedReads with no test; only uiWith was tested
- 4 fixed [test-table-field-never-read]: TestN96_SavedStartRaisedToOwnMessage's table had an `in` field no row used
- 5 fixed [doc-comment-updated-behavior-change]: unread.go comments still said the saved cursor places the divider only
- 6 fixed [edited-markdown-lines-left-unwrapped]: a NOTES N100 line at 136 columns after a fixup
