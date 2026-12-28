<?php

// Prints the HTML of the page of the web interface whose path is the second argument, as the user with the e-mail
// address in the first argument sees it, and fails if the answer is not 200. firefly.sh page pipes this file into php in
// the container, whose working directory is the Firefly III installation. It runs the request in this process with the
// user set, because APP_ENV=testing keeps sessions in memory, so a login over HTTP is lost with its answer.

declare(strict_types=1);

require 'vendor/autoload.php';
$app = require 'bootstrap/app.php';
$kernel = $app->make(Illuminate\Contracts\Http\Kernel::class);
$request = Illuminate\Http\Request::create($argv[2]);
$app->instance('request', $request);
$kernel->bootstrap();
$app['auth']->guard('web')->setUser(FireflyIII\User::where('email', $argv[1])->firstOrFail());

$response = $kernel->handle($request);
if ($response->getStatusCode() !== 200) {
    fwrite(STDERR, 'status ' . $response->getStatusCode() . ' for ' . $argv[2] . PHP_EOL);
    exit(1);
}
fwrite(STDOUT, $response->getContent());
