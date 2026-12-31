# Nobody closes a finished increment in the plan

M4.1 stayed "Now" after its last slice (#776), and #757 to #792 left their
"Design coverage" lines open (2 hits; found in #794's review). Fix: slice-brief,
step 4, also moves an increment whose slices are all done to "Done"; pr-ready
checks a slice's coverage lines; `maintain.py plan` lists what was missed.
Size: S.
