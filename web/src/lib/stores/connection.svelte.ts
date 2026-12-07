// Connection dot in the top bar (stage-0 spec, "Shell"): ok green / retrying amber / offline grey.
class Connection {
	state = $state<'ok' | 'retrying' | 'offline'>('ok');
	#fails = 0;
	ok() {
		this.#fails = 0;
		this.state = 'ok';
	}
	failed() {
		this.#fails++;
		this.state = this.#fails >= 3 ? 'offline' : 'retrying';
	}
}
export const connection = new Connection();
