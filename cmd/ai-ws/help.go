package main

const help = `ai-ws: one jj workspace per coding agent, landed through td review.

COMMANDS
  ai-ws task ID [--on BOOKMARK] [--no-focus] [--force]
                           add workspace ../<repo>-NAME for td task ID and open a herdr
                           tab running a session of $HERDR_AGENT (default claude) in the
                           task's agent (see AGENTS) with TD_TASK=ID, told to work it. NAME is a slug of the title (at
                           most 30 characters, -2, -3 on collisions); the task gets
                           bookmark:NAME. Builds on BOOKMARK, or trunk(). Refused for a
                           task that is not open or lacks a description or acceptance
                           criteria (a plan task needs no criteria). Also refused,
                           unless --force, for a task on hold, deferred past today, or
                           with a dependency not in review or closed (a plan task:
                           not closed), and for an epic none of whose open children could
                           start (each child is listed with what stops it). A task whose
                           agent is gone gets a new one on its bookmark (and is
                           unblocked). --no-focus leaves focus where it is (W in td
                           monitor uses it)
  ai-ws NAME               the same without a task: workspace and bookmark NAME on the
                           current change's parent, no label, no prompt
  ai-ws land NAME          move NAME forward over commits its agent made past it, rebase
                           it onto trunk(), then open a PR and hand it to the agent, or
                           push it as trunk when the repo sets ai-ws.land=push. Waits
                           while a bookmark below it is not on trunk yet
  ai-ws done NAME          remove the workspace and close its tab (refused while it has
                           uncommitted changes)
  ai-ws validate pass|fail ID VERDICT
                           a validate session's verdict on task or epic ID (see VALIDATION)
  ai-ws validate gap EPIC REPORT
                           report the gaps an epic's validation found, for the user to steer
  ai-ws validate steered EPIC
                           end steering once the agreed fix tasks are created
  ai-ws tell NAME MESSAGE  prompt the agent in NAME's tab once it is idle
  ai-ws reply PR MESSAGE   comment on PR as the caller, ending with the marker that tells
                           watchd an agent wrote it
  ai-ws pickup on|off      let watchd start agents on this repo's tasks, or stop it
  ai-ws prune              remove workspaces whose bookmark reached trunk, was deleted, or
                           whose PR merged; start following open PRs it finds. watchd
                           does the same on its own, except for deleted bookmarks
  ai-ws status             one row per workspace: its bookmark, td tasks, agent, PR and
                           CI. Flags a PR without an agent, a bookmark whose tasks are
                           all closed but that has not landed, a stale workspace
                           (bookmark gone, on trunk or merged, or no task and no tab),
                           and an open task whose bookmark has no workspace. A column
                           it can't read (herdr down, no network) shows ?
  ai-ws doctor [--json]    list what in this repo needs your attention, one finding per
                           problem with its subject, what is wrong and a fix (a command
                           when the fix is mechanical, else the decision to make). Tasks:
                           not specified, an unknown or duplicate agent: label, a
                           bookmark: label whose bookmark is gone, an open, in-progress
                           or blocked task whose bookmark has no live agent, in review
                           without a bookmark, a missing dependency, a repo: label ai-ws
                           doesn't know, dependencies on separate branches. Config:
                           config.json does not parse, $HERDR_AGENT or a configured
                           harness ai-ws doesn't know (claude, opencode), an agent
                           without settings for $HERDR_AGENT's harness, an unreadable or
                           empty agent token file, an invalid ai-ws.max-agents. Changes
                           nothing; exits 1 when it finds anything. --json prints a JSON
                           array of {kind, subject, message, fix}
  ai-ws whoami             print the GitHub account this repo is handled as
  ai-ws log [-f]           print the debug log (-f: keep following it): every ai-ws and
                           td-review run with its outcome, notifications, and messages
                           sent to agents
  ai-ws watchd             run the background service (normally started for you)

  td-review ID | td-review | td-review approve [--all] | td-review go [ID] | td-review --closed ID
                           see td-review --help

HOW IT FITS TOGETHER
  A td task carries bookmark:NAME (and repo:<dir> when the bookmark lives in another
  repo under ~/Projects). Press d in td monitor, or run td-review ID, to read the
  bookmark's diff; press o to jump to the agent working on it. Closing the last task
  with that label lands the bookmark: watchd does it within seconds, so td approve
  returns at once. In PR mode the agent stays until the PR merges: watchd relays review
  comments and failing checks to it. After the merge (or a push to trunk), the agent is
  asked to add a "Session summary:" td comment to its tasks; the workspace and tab go
  once it has, after 20 minutes without one, or at once when the agent is gone.
  Stacked bookmarks wait for the one below to reach trunk, then land on their own once
  their tasks are closed.

  In every repo ai-ws knows, watchd also returns a rejected task's review comments to
  its agent, and blocks a task whose agent is gone ("agent gone") or whose stacked
  bookmark a rebase left conflicted (naming the files). ai-ws task ID restarts it.

VALIDATION (validate label)
  A task labelled validate is validated when it enters review: watchd labels it
  validating (still in_review in td) and starts a session in the validate agent in
  workspace ../<repo>-NAME-validate, stacked on the task's bookmark. The session ends
  it with ai-ws validate: pass comments "Validated: VERDICT" on the task, fail rejects
  it with VERDICT as the reason, which returns it to its build session. Either way the
  validating label comes off, and the workspace, tab and bookmark go once the session
  is idle. A session gone without a verdict is replaced; each review is validated
  once. Validate sessions count against ai-ws.max-agents. td-review approve warns
  before approving a validating task, but approves it.

  Every epic is validated, against its acceptance criteria, once all its tasks are in
  review or closed: on the top of their stack, in workspace NAME-validate-epic. Its
  session passes it, or reports its gaps with ai-ws validate gap, which comments the
  report on the epic, blocks it and waits in its tab for the user to steer. Once they
  have, the session creates the agreed fix tasks in the epic, records dismissed gaps
  as accepted, and runs ai-ws validate steered, which unblocks the epic. When every
  fix task is in review, a fresh session revalidates every outcome. An epic without
  acceptance criteria is labelled needs-info and not validated; one whose tasks are on
  separate branches is not validated, and watchd says so.

UNATTENDED PICKUP (ai-ws pickup on)
  watchd starts agents with ai-ws task on tasks that can be picked up: open, specified
  (a description and acceptance criteria), without the hold or needs-info label, not
  deferred, without a bookmark: label, and with every dependency in review or closed.
  Higher priority goes first, then older. When a dependency is still in review, the new
  bookmark is built on top of the dependency's.
  - An open task that is not specified gets the needs-info label and one comment naming
    the missing field; the label comes off once the field is filled in.
  - hold keeps a specified task from starting until you remove the label; td defer
    parks it until a date.
  - A rejected task whose agent is gone gets a new agent on the same bookmark.
  - A task naming an agent: that is not configured, or more than one, counts as not
    specified: it gets needs-info and a comment naming the agent.

AGENTS (agent:NAME label)
  Each task's session starts in one agent: the one its agent:NAME label names, else
  plan for an epic and build for anything else. ai.ws.agents (Nix) says how each
  harness starts it: claude gets the listed arguments (--permission-mode plan), and an
  opencode session is created in the agent and then opened (ai-ws session-exec), since
  opencode has no flag for it. A default agent with no settings for the harness starts
  the harness as it is; a named one that is missing is refused, as is more than one
  agent: label. ai-ws NAME, which has no task, starts the harness as it is. Validate
  sessions start in validate, or the harness as it is without settings for it.

  A plan task is one whose agent is plan. Its plan is a Plan: comment on it, so it
  needs a description but no acceptance criteria, and approving it drops its bookmark
  and workspace instead of landing them (kept, with a notification, if they carry
  commits). A task depending on it waits for approval, not review, and its opening
  prompt names the plan tasks to read.

SETUP, ON EACH MACHINE
  1. Switch to a configuration that includes the ai capability, then open a new shell
     (td's hooks come from TD_REVIEW_COMMAND and TD_CLOSE_HOOK).
  2. Check watchd runs: systemctl --user status ai-ws-watchd (Linux),
     launchctl list | grep ai-ws (macOS).
  3. Log gh in to every GitHub account you use (gh auth login; gh auth status lists
     them), and check ai-ws whoami in a repo of each.

PER-REPO SETTINGS (jj config set --repo KEY VALUE)
  ai-ws.land = push        push to trunk instead of opening a PR (default: pr)
  ai-ws.pickup = true      let watchd start agents on tasks on its own (default: off);
                           set it with ai-ws pickup on, which also registers the repo
  ai-ws.herdr-workspace = LABEL
                           open every new agent tab (ai-ws NAME, ai-ws task, watchd) in the
                           herdr workspace labelled LABEL, creating it when missing
                           (default: the workspace ai-ws runs in, else the focused one)
  ai-ws.max-agents = N     most agents watchd keeps working on the repo's tasks
                           (default 2), validate sessions included; agents waiting on a
                           blocked or in-review task stay open but don't count
  ai-ws.github-login = L   handle the repo as GitHub account L. Otherwise the account
                           comes from jj's user.email when it is a GitHub noreply address
                           (ID+LOGIN@users.noreply.github.com), else from the account the
                           push remote's SSH key belongs to.

WATCHD INTERVALS (environment of the service)
  AI_WS_CHECK_INTERVAL     seconds between task and agent checks: pickup, rejections,
                           dead agents, conflicts (default 30)
  AI_WS_WATCH_INTERVAL     seconds between GitHub polls and prunes (default 120)

AGENT GITHUB ACCOUNT (optional)
  By default agents use your gh login, so on GitHub their replies look like yours.
  watchd then tells them apart by a hidden marker agents end every PR comment with
  (<!-- ai-ws -->), and a PR opened as you cannot be approved by you.

  ai.github.agentTokenFiles."<your login>" = "<token file>" (Nix) gives the agents in
  that login's repos a token of their own:
  - a token of a separate account (a machine user) makes it the agents' identity: it
    opens their PRs, so you can approve them, and watchd ignores its comments.
    Create the account, give it a fine-grained token with pull-request write access
    to the repos (add it as a collaborator on private ones), store the token as an
    .age secret readable by your user, and point the option at its path.
  - a token of your own account (a PAT scoped to fewer repos or permissions) only
    narrows what agents can do; replies still look like yours and the marker is used.
  ai-ws whoami shows which applies. New agent tabs pick it up; running ones keep the
  token they started with.

FILES
  ~/.config/ai-ws/config.json   written by home-manager (agent token files, agents)
  ~/.local/state/ai-ws/         followed PRs, waiting bookmarks, queued agent
                                messages, locks, cached account lookups
  ~/.local/state/ai-ws/ai-ws.log  the debug log (trimmed past 1 MB)
`
