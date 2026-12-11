<script lang="ts">
	import LegalPageTemplate from '$lib/components/templates/legal-page/LegalPageTemplate.svelte';
	import { legalDraft, legalUpdated, logRetention, operator } from '$lib/legal/operator';
</script>

<svelte:head><title>Privacy statement · ta11y</title></svelte:head>

<LegalPageTemplate title="Privacy statement" updated={legalUpdated} draft={legalDraft}>
	<p>
		This statement says what ta11y keeps about you, why, who else sees it, how long it is kept and
		what you can ask for. ta11y keeps as little as it needs and sells nothing.
	</p>

	<h2>Who is responsible</h2>
	<p>
		ta11y is run by {operator.name}, a private person in {operator.country}, who is the controller
		of your data under the General Data Protection Regulation (GDPR). Reach the operator at
		<a href={`mailto:${operator.email}`}>{operator.email}</a>; see also the
		<a href="/contact">contact page</a>.
	</p>

	<h2>What ta11y stores</h2>
	<ul>
		<li>
			<strong>Your account.</strong> An account id, your email address, and per identity provider you
			sign in with a pseudonymous identifier it gives you. No password: ta11y never sees one.
		</li>
		<li>
			<strong>Your ledger.</strong> What you import or enter: transactions with their date, amount, description
			and note, and the tags, purposes, ignore rules and recurring items you add; portfolio trades and
			positions; asset classes and their worth; your wealth goal. Bank descriptions often name the people
			and businesses you paid or were paid by, sometimes with their account number.
		</li>
		<li>
			<strong>Your imports.</strong> When each statement was imported and how many rows it held. The uploaded
			file itself is deleted once the import has finished. Credit card statements are stored without the
			card number.
		</li>
		<li>
			<strong>Your sessions and connected apps.</strong> When a session or an app's access was granted
			and when it expires. Session and access tokens are stored only as hashes.
		</li>
	</ul>

	<h2>If you are in someone else's statement</h2>
	<p>
		The bank statements people import name whoever they paid or were paid by. If that is you, your
		name and possibly your account number are part of their ledger, which only they can see. ta11y
		does not contact everyone it reads about; you can still use the rights below by writing to the
		contact address.
	</p>

	<h2>Why, and on what basis</h2>
	<ul>
		<li>
			<strong>To provide ta11y to you</strong> — signing you in and keeping, analysing and showing your
			ledger. This is necessary to perform the agreement you enter by using ta11y (GDPR article 6(1)(b)).
		</li>
		<li>
			<strong>To keep ta11y secure and working</strong> — technical logs, below. This is ta11y's legitimate
			interest in running a secure service (article 6(1)(f)).
		</li>
	</ul>
	<p>
		ta11y does not use your data for advertising, does not profile you, and makes no automated
		decisions about you.
	</p>

	<h2>Who else receives it</h2>
	<ul>
		<li>
			<strong>Google Cloud</strong> hosts ta11y and its database in the europe-west1 region (Belgium)
			as a processor for the operator.
		</li>
		<li>
			<strong>Your identity provider</strong> (Google) handles your sign-in and tells ta11y your email
			address and identifier. It processes your sign-in under its own privacy terms.
		</li>
		<li>
			<strong>An AI app you connect</strong>, such as Claude or ChatGPT, only after you consent to
			it on ta11y's consent page. It can then read your cashflow and portfolio and, if you allowed
			it, change your cashflow. That app's provider (for example Anthropic or OpenAI) processes what
			it reads under its own terms, possibly outside the European Union. You can disconnect it at
			any time under <strong>Connected apps</strong>.
		</li>
	</ul>
	<p>
		Market prices come from data providers that ta11y asks by listing symbol only; no data about you
		is sent to them. Google is a US company; transfers to the US rely on the EU-US Data Privacy
		Framework and Google's standard contractual clauses.
	</p>

	<h2>Cookies</h2>
	<p>ta11y sets two cookies, both strictly necessary, so it asks no consent for them:</p>
	<ul>
		<li><strong>mft_session</strong> keeps you signed in, for up to 30 days.</li>
		<li><strong>mft_auth_flow</strong> secures a sign-in in progress, for at most 10 minutes.</li>
	</ul>
	<p>There are no analytics, advertising or third-party cookies.</p>

	<h2>Logs</h2>
	<p>
		ta11y records technical events, such as a sign-in, with your account id. Its logs never hold
		your email address or anything from your ledger. Google Cloud also keeps request logs: each
		holds your IP address and the address requested, and a search in your ledger puts what you
		searched for in that address. Logs are kept for {logRetention}.
	</p>

	<h2>How long</h2>
	<p>
		Your account and ledger are kept for as long as your account exists. Ask for your account to be
		deleted and everything held for it is erased: your account, sessions, connected apps, ledger,
		portfolio, assets, wealth goal and the record of your imports. Database backups are kept for 7
		days, so erased data is gone from them within a week; logs expire on their own.
	</p>

	<h2>Your rights</h2>
	<p>
		You can ask for access to your data, to correct it, to erase it, to restrict or object to its
		processing, and to receive it in a portable form. Much of this you can do yourself: correct your
		ledger in the app, and export it as JSON from <strong>Export and import data</strong> in the
		account menu. For anything else, write to
		<a href={`mailto:${operator.email}`}>{operator.email}</a>; you get an answer within a month.
	</p>
	<p>
		You can also complain to the Dutch data protection authority, the
		<a href="https://autoriteitpersoonsgegevens.nl" rel="noopener noreferrer"
			>Autoriteit Persoonsgegevens</a
		>.
	</p>

	<h2>Changes</h2>
	<p>When this statement changes, the date at the top changes with it.</p>
</LegalPageTemplate>
