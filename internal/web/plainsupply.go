package web

// supplyWordings say what went wrong while plugins were got from the owner's
// Git server.
var supplyWordings = []wording{
	says("problem.git.address", `this is no address of a repository`),
	says("problem.git.key", `the Git server: the key is refused`),
	says("problem.git.busy", `the Git server: too many requests`),
	says("problem.git.status", `the Git server: status `),
	says("problem.git.norepo", `the Git server shows no such repository`),
	says("problem.git.plain", `the Git server offers a file without encryption`),
	says("problem.git.answer", `the Git server (?:answers in an unknown way|redirects to where)`),
	says("problem.git.signin", `the Git server gives no access any more`),
	says("problem.git.stale", `this sign-in is over`),
	says("problem.git.client", `the sign-in needs the ID of the application`),
	says("problem.git.switched", `another repository was named meanwhile`),
	says("problem.git.none", `no repository of plugins is named`),
	says("problem.git.nokey", `the access to the Git server cannot be kept`),
	says("problem.package.none", `the repository has no package of this plugin|there is no version before`),
	says("problem.package.busy", `a plugin is just put in place`),
	says("problem.package.sum", `the package does not fit its checksum`),
	says("problem.package.other", `the plugin in the package is another`),
	says("problem.package.big", `the file is too big`),
	says("problem.package.stuck", `a swap of this plugin stuck halfway`),
	says("problem.package", `the package is damaged or holds what none may`),
}
