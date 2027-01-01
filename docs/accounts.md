# Accounts and sign-in

Everyone signs in to the hub with an email and a password. Accounts come from invites: a hub admin invites
people to create their own workspace, and a workspace member with the `invites.manage` permission invites people
to that workspace. The first hub admin is created on the command line during the [install](install.md).

Two-factor sign-in adds a code from an authenticator app after the password. It is optional for every account,
hub admins included, and a workspace owner can require it from everyone who opens the workspace. The
requirements are in the [Stage 18 spec](spec/impl/stage-18/00-totp.md).

## The account page

Open the menu with your name and choose **Account**:

- **Profile**: your name, time zone and language. The email cannot be changed.
- **Password**: the current password and the new one, at least 10 characters. Changing it signs you out on every
  other device.
- **Two-factor sign-in**: see below.
- **Sessions**: the browsers signed in to your account. Revoke one, or sign out everywhere.
- **API tokens**: access for your scripts, see [API](api.md). A new password and signing out everywhere leave them
  working.

Repeated wrong passwords slow sign-in down for that email and address, but never lock the account.

## The sidebar menu

Choose **Customize menu** under the sections to arrange them for yourself:

- drag a section to its place, or move it with the arrow keys on its handle;
- click the eye to hide a section you do not need. It stays one click away under **More**, which also shows the number
  of problems in the hidden sections;
- **Reset** brings the standard menu back.

A right click on a section hides it without opening this mode. The menu is saved in your account: it is the same in all
your workspaces and on every device, and nobody else's menu changes. **Overview** can be moved but not hidden, and
**Notifications**, **Settings** and **Admin** stay a group of their own at the end.

## Two-factor sign-in

Any app that shows TOTP codes works: a phone authenticator app or a password manager.

### Turn it on

1. In **Account → Two-factor sign-in**, choose **Turn on** and enter your password.
2. Scan the QR code with the app, or type the secret into it by hand.
3. Enter the 6-digit code the app shows and choose **Turn on**. The setup is valid for 10 minutes.
4. Save the ten recovery codes: copy them or download them as a text file. They are shown only once.

Turning two-factor sign-in on signs you out on every other device.

### Sign in with it

After the password, the hub asks for a code. Enter the current code from the app. The step is valid for
5 minutes and takes 5 wrong codes; after that, enter the password again. Each code works once, so wait for the
next one if the app still shows a code you have just used.

An account takes 20 wrong app codes an hour from all devices together. Past that the code step asks you to wait, and
a recovery code still signs you in. If you did not enter those codes yourself, somebody knows your password: change it.

### Recovery codes

A recovery code replaces the app's code at sign-in when you have no access to your phone. Each one works once;
the account page shows how many are left. Recovery codes work at sign-in and for turning two-factor sign-in off,
not for the other confirmations below.

To get a fresh set, choose **New recovery codes** and enter your password and a code from the app. The old codes
stop working.

### Confirmations that ask for the code

With two-factor sign-in on, these actions ask for a code from the app as well as the password:

- changing your password, turning two-factor sign-in off and making new recovery codes;
- for hub admins: making someone an admin or removing admin rights, disabling or enabling a user, resetting a
  user's two-factor sign-in, deleting a workspace, giving it a new owner or inviting one, inviting someone to make a
  new workspace, changing a workspace's limits, adding yourself to a workspace, changing or removing the SMTP
  settings, the hub's Telegram bot or the network check targets, changing the hub's addresses, and lowering how long
  history or how many hub backups are kept;
- in a workspace: inviting someone, changing a member's role or permissions, removing a member, and for its owner,
  handing the workspace over to another member and no longer requiring two-factor sign-in;
- creating an [API token](api.md);
- backup read access (restore commands), allowing a large backup cleanup, replacing the key of a workspace's bucket, and
  proposing or approving a change of where its dumps are stored.

### Turn it off

Choose **Turn off** and enter your password and a code from the app or a recovery code. This also signs you out on
every other device. If a workspace you belong to requires two-factor sign-in, you cannot open it until you turn it
on again.

## Lost phone

1. Sign in with a recovery code, then turn two-factor sign-in off under **Account** with your password and another
   recovery code, and turn it on again with the new phone. Each recovery code works once.
2. No recovery codes left: ask a hub admin to reset it. Under **Admin → Users**, **Reset two-factor** turns it off
   for that user and ends all their sessions. The user then signs in with the password alone and turns it on again
   with the new phone.
3. A hub admin's two-factor sign-in is reset only on the hub's command line, never in the admin panel:

   ```sh
   docker compose exec watchet /watchet user reset-2fa EMAIL
   ```

Both resets are recorded in the audit log.

## Require two-factor sign-in in a workspace

The workspace owner turns on **Settings → Security → Require two-factor sign-in**. The owner needs two-factor
sign-in on for their own account first. Turning the requirement off asks for the owner's password and code.

While the requirement is on, the hub refuses requests to the workspace from anyone without two-factor sign-in,
hub admins included, and a member without it sees only a screen asking them to turn it on. Their other workspaces
work as usual. The owner, members holding `members.manage` and hub admins see a **2FA** mark next to
each member in **Settings → Members**. A hub admin also needs two-factor sign-in to pick a new owner for such a
workspace under **Admin → Workspaces → Transfer ownership**, because that dialog lists the workspace's members.

## Remove a member

**Settings → Members → Remove** ends the member's access at once. Notification channels they added keep sending
alerts, to their own chat or mailbox too, so the dialog lists the ones that are on and offers to turn them off as
well; this needs the permission to manage alerts. A very old channel, whose creation is no longer in the audit log, is
missing from that list: look through **Notifications → Channels** as well. Disabling an account under
**Admin → Users** does not touch channels.
