# Boxr launch playbook

This is a preparation guide. The project owner should write community posts and replies personally and be present to answer technical questions.

## Positioning

Core message supplied for the project:

> A mini container engine in Go, built from scratch with Linux namespaces and cgroups.

Supporting line:

> Follow the core container path in an afternoon; explore the optional subsystems when you want to go deeper.

Accuracy note: the current repository contains 207 Go files across the CLI and internal packages. The afternoon-sized reading promise applies to the guided core execution path, not every feature and test in the repository.

## GitHub About metadata

**Suggested description**

A learning-first Linux container engine in Go. Explore namespaces, cgroup v2, and root filesystem isolation by following the runtime code.

**Suggested topics**

go, containers, linux, namespaces, cgroups, docker, learning

The repository About description and Topics are not updated by this playbook; set them in GitHub's repository About panel.

## Four-week execution plan

### Week 1 — make the repository understandable

- [x] Rewrite the README opening around the learning angle.
- [x] Add a quick start and a short explanation of namespaces, cgroup v2 and filesystem setup.
- [x] State clearly that Boxr is not an OCI Runtime Specification implementation, a production runtime or a Docker replacement.
- [x] Add a guided path through the core source files.
- [x] Prepare Show HN, subreddit, technical article and measurement materials.
- [ ] Update GitHub repository description and topics using the metadata above.
- [ ] Run the quick start on a clean Linux host and verify the exact command output before inviting strangers to try it.

### Week 2 — Go and systems communities

**Hacker News / Show HN**

Hacker News requires a runnable project that people can try, a title beginning with Show HN, and the maker to be present in the discussion. Its current guidelines also prohibit generated or AI-edited text in posts and comments. For that reason, this repository contains a fact sheet and a first-comment outline, not paste-ready AI-written copy. Write the final title, first comment and every reply yourself.

Before posting:
- Verify the quick start on a clean Linux machine and list all prerequisites.
- Link directly to the repository or runnable release, not a landing page.
- Explain why you built Boxr and one thing you learned from the kernel-level work.
- Do not ask friends to vote or comment. Do not automate the submission.
- Stay available to answer substantive questions.

Official rules: https://news.ycombinator.com/showhn.html and https://news.ycombinator.com/newsguidelines.html

**r/golang**

Use the current weekly Small Projects thread rather than making a standalone promotion post. The thread is explicitly intended for project sharing and has looser posting standards. Keep the post short, identify it as your own project, describe the Go/kernel learning angle, and include the repo plus one easy-to-follow starting point. Re-check the newest thread on posting day.

Current thread example (1 December 2026): https://www.reddit.com/r/golang/comments/1y9i65n/small_projects/

**Comment routine**

- Check the thread and notifications regularly on launch day.
- Answer questions with concrete implementation details or links to existing docs.
- Acknowledge limitations plainly; do not argue with criticism or manufacture engagement.

### Week 3 — Linux and technical readers

**r/linux**

A technical post can fit the community, but its self-promotion rule asks contributors to post more than their own material, interact with comments, and keep original-content posts to no more than 10% of their submissions. Check your own recent posting ratio first. Lead with one kernel lesson—such as PID namespaces, cgroup v2 ordering, or private mount propagation—not a list of Boxr features. Do not post if you cannot meet the participation rule.

**r/programming**

Do not submit an "I made this" project demo or a link-only GitHub post. The subreddit distinguishes technical write-ups from product promotion: the implementation lesson must be the focus. Prepare a substantive article about the container startup path and use Boxr as the concrete example. Re-check current rules and moderation guidance immediately before submitting. Avoid AI-written copy; write the final article and post in your own words.

**Article publication and newsletter pitch**

- Publish the technical article on your own blog or dev.to only after verifying every code reference and reproducing the commands.
- For Go Weekly / Golang Weekly, pitch a finished, useful technical article rather than a launch announcement. Check current editorial contact and submission options at https://cooperpress.com/hello; an older 2019 issue lists an email address that should not be assumed current.
- Consider adjacent Go and Linux systems newsletters only after the article is public and the material is genuinely useful without requiring readers to adopt Boxr.

### Week 4 — contributors and measurement

- [x] Add bounded, contributor-friendly issues with the good first issue label.
- [ ] Review which channel brought useful technical discussion, not only raw clicks.
- [ ] Publish one follow-up deep dive (for example, cgroup v2 setup or managed bridge networking) based on real questions.
- [ ] Record stars, forks, issue/PR activity and available referral data in REPORT-TEMPLATE.md.
- [ ] Decide whether to repeat a channel based on measured engagement and the quality of feedback.

## Show HN author worksheet

**Title:** write your own title. It must begin with Show HN and should describe the thing readers can run, without hype.

**First comment — write in your own words:**
1. What made you want to understand how Linux containers work?
2. What does Boxr demonstrate today?
3. How can someone try the safe dry-run, then run a real Linux process?
4. What do namespaces, cgroup v2 and rootfs setup each contribute?
5. What is deliberately unsupported or unsafe?
6. Which part of the implementation would you most like feedback on?

Do not ask for votes, stars or comments. Do not use generated or AI-edited wording on Hacker News.

## Likely technical questions — answer notes

- **Is Boxr OCI-compliant?** No. It has selected OCI image/registry and Docker archive workflows, but it is not an OCI Runtime Specification implementation. State the distinction.
- **Is this a Docker replacement?** No. It is a learning-first engine with some Docker-like workflows and a limited Engine API; compatibility is incomplete.
- **Can it run untrusted code?** No. It is not a hardened security boundary. Do not run untrusted workloads.
- **How are processes isolated?** Linux namespaces provide separate views of selected kernel resources. The exact set depends on runtime options.
- **How are resource limits applied?** The host-side launcher configures a cgroup v2 child before releasing the helper to execute the workload.
- **How does filesystem isolation work?** Boxr makes mount propagation private, prepares the requested rootfs and mounts, optionally uses OverlayFS, then changes root when a rootfs is supplied.
- **Does it need root?** Container execution needs Linux namespace and mount permissions; root or an appropriately delegated capability/cgroup setup is usually required. Check host support rather than promising rootless operation everywhere.
- **Does it work on macOS or Windows?** CLI-only builds are supported there; container execution is Linux-only.
