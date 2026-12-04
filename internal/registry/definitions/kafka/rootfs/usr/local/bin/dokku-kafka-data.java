// dokku-kafka-data exports, imports and resets the data of a kafka service.
//
// Called as:
//   export    writes every topic to stdout
//   import    replaces every topic with the ones read from stdin
//   reset     deletes every topic
//
// It is run from source beside the service, with kafka's own client, and reaches
// the service on the loopback interface, which takes no password.
//
// A dump is gzipped, and holds, in order: the topics, how far each consumer group
// has read, the messages and a count of them. A dump that was cut short has no
// count, which is how an import tells before it replaces anything.

import java.io.BufferedInputStream;
import java.io.BufferedOutputStream;
import java.io.DataInputStream;
import java.io.DataOutputStream;
import java.io.EOFException;
import java.io.FileDescriptor;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.io.PrintStream;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.nio.file.StandardCopyOption;
import java.time.Duration;
import java.util.ArrayList;
import java.util.Collection;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.Properties;
import java.util.Set;
import java.util.TreeMap;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.atomic.AtomicReference;
import java.util.zip.GZIPInputStream;
import java.util.zip.GZIPOutputStream;

import org.apache.kafka.clients.admin.Admin;
import org.apache.kafka.clients.admin.AlterConfigOp;
import org.apache.kafka.clients.admin.Config;
import org.apache.kafka.clients.admin.ConfigEntry;
import org.apache.kafka.clients.admin.GroupListing;
import org.apache.kafka.clients.admin.NewTopic;
import org.apache.kafka.clients.admin.TopicDescription;
import org.apache.kafka.clients.consumer.ConsumerRecord;
import org.apache.kafka.clients.consumer.KafkaConsumer;
import org.apache.kafka.clients.consumer.OffsetAndMetadata;
import org.apache.kafka.clients.producer.KafkaProducer;
import org.apache.kafka.clients.producer.ProducerRecord;
import org.apache.kafka.common.GroupState;
import org.apache.kafka.common.GroupType;
import org.apache.kafka.common.KafkaFuture;
import org.apache.kafka.common.TopicPartition;
import org.apache.kafka.common.config.ConfigResource;
import org.apache.kafka.common.errors.GroupIdNotFoundException;
import org.apache.kafka.common.errors.TopicExistsException;
import org.apache.kafka.common.errors.UnknownTopicOrPartitionException;
import org.apache.kafka.common.header.Header;
import org.apache.kafka.common.header.internals.RecordHeader;
import org.apache.kafka.common.serialization.ByteArrayDeserializer;
import org.apache.kafka.common.serialization.ByteArraySerializer;

class DokkuKafkaData {
    static final String SERVER = "127.0.0.1:9095";
    static final String MAGIC = "dokku-kafka-1";

    static final int RECORD = 1;
    static final int END = 2;

    // how long the server may go without answering before a command gives up
    static final Duration PATIENCE = Duration.ofMinutes(2);

    // the largest value a dump is believed about
    static final int MAX_VALUE_BYTES = 256 * 1024 * 1024;

    // just short of the 100m the server takes in one request
    static final int MAX_REQUEST_BYTES = 99 * 1024 * 1024;

    // what a topic has while its messages are loaded, in place of its own settings.
    // Those can have changed since a message was written, and would then refuse it,
    // or give it the time of the import
    static final Map<String, String> LOADING = Map.of(
            "cleanup.policy", "delete",
            "compression.type", "producer",
            "max.message.bytes", String.valueOf(MAX_REQUEST_BYTES),
            "message.timestamp.after.max.ms", String.valueOf(Long.MAX_VALUE),
            "message.timestamp.before.max.ms", String.valueOf(Long.MAX_VALUE),
            "message.timestamp.type", "CreateTime",
            "retention.bytes", "-1",
            "retention.ms", "-1");

    // a failure with nothing to add to its message
    static class Refused extends Exception {
        Refused(String message) {
            super(message);
        }
    }

    record Topic(String name, int partitions, Map<String, String> configs) {}

    record Position(TopicPartition partition, long offset, String metadata) {}

    record Message(TopicPartition partition, long offset, long timestamp, byte[] key, byte[] value, List<Header> headers) {}

    public static void main(String[] args) throws Exception {
        // the client's logger says it has nowhere to log to as it is first used
        PrintStream stderr = System.err;
        System.setErr(new PrintStream(OutputStream.nullOutputStream()));
        org.slf4j.LoggerFactory.getILoggerFactory();
        System.setErr(stderr);

        String action = args.length == 1 ? args[0] : "";
        try (Admin admin = Admin.create(clientProperties())) {
            switch (action) {
                case "export" -> {
                    try (OutputStream out = new FileOutputStream(FileDescriptor.out)) {
                        export(admin, out);
                    }
                }
                case "import" -> importDump(admin, System.in);
                case "reset" -> deleteTopics(admin, topicNames(admin));
                default -> throw new Refused("expected export, import or reset");
            }
        } catch (Refused e) {
            System.err.println(e.getMessage());
            System.exit(1);
        } catch (Exception e) {
            System.err.println("unable to " + action + ": " + describe(e));
            System.exit(1);
        }
    }

    static Properties clientProperties() {
        Properties properties = new Properties();
        properties.put("bootstrap.servers", SERVER);
        return properties;
    }

    static String describe(Throwable e) {
        Throwable cause = e instanceof ExecutionException && e.getCause() != null ? e.getCause() : e;
        return cause.getMessage() == null ? cause.toString() : cause.getMessage();
    }

    // the topics an app made, leaving out the ones kafka keeps for itself
    static Set<String> topicNames(Admin admin) throws Exception {
        return admin.listTopics().names().get();
    }

    // ---- export

    static void export(Admin admin, OutputStream stream) throws Exception {
        List<Topic> topics = describeTopics(admin);
        Map<String, Integer> indexes = new HashMap<>();
        List<TopicPartition> partitions = new ArrayList<>();
        for (Topic topic : topics) {
            indexes.put(topic.name(), indexes.size());
            for (int i = 0; i < topic.partitions(); i++) {
                partitions.add(new TopicPartition(topic.name(), i));
            }
        }

        DataOutputStream out = new DataOutputStream(new BufferedOutputStream(new GZIPOutputStream(stream, 65536), 65536));
        writeString(out, MAGIC);
        out.writeInt(topics.size());
        for (Topic topic : topics) {
            writeString(out, topic.name());
            out.writeInt(topic.partitions());
            out.writeInt(topic.configs().size());
            for (Map.Entry<String, String> config : topic.configs().entrySet()) {
                writeString(out, config.getKey());
                writeString(out, config.getValue());
            }
        }

        Properties properties = clientProperties();
        // a message of a transaction that was never committed is not one an app
        // ever sees
        properties.put("isolation.level", "read_committed");
        properties.put("enable.auto.commit", "false");
        properties.put("allow.auto.create.topics", "false");
        properties.put("auto.offset.reset", "earliest");
        try (KafkaConsumer<byte[], byte[]> consumer =
                new KafkaConsumer<>(properties, new ByteArrayDeserializer(), new ByteArrayDeserializer())) {
            // where each partition ends now is where its export ends, so that a
            // topic being written to does not keep it going. A group may have read
            // past that by the time it is asked, which an import holds it to
            Map<TopicPartition, Long> ends = consumer.endOffsets(partitions);
            writeGroups(admin, out, indexes);

            long count = writeMessages(consumer, ends, out, indexes);
            out.writeByte(END);
            out.writeLong(count);
        }
        out.close();
    }

    static List<Topic> describeTopics(Admin admin) throws Exception {
        Collection<String> names = topicNames(admin);
        Map<String, TopicDescription> descriptions = admin.describeTopics(names).allTopicNames().get();

        List<ConfigResource> resources = new ArrayList<>();
        for (String name : names) {
            resources.add(new ConfigResource(ConfigResource.Type.TOPIC, name));
        }
        Map<ConfigResource, Config> configs = admin.describeConfigs(resources).all().get();

        List<Topic> topics = new ArrayList<>();
        for (ConfigResource resource : resources) {
            Map<String, String> set = new TreeMap<>();
            for (ConfigEntry entry : configs.get(resource).entries()) {
                // only what was set on the topic, so it takes the defaults of the
                // server it is imported into for the rest
                if (entry.source() == ConfigEntry.ConfigSource.DYNAMIC_TOPIC_CONFIG && entry.value() != null) {
                    set.put(entry.name(), entry.value());
                }
            }
            topics.add(new Topic(resource.name(), descriptions.get(resource.name()).partitions().size(), set));
        }
        return topics;
    }

    static void writeGroups(Admin admin, DataOutputStream out, Map<String, Integer> indexes) throws Exception {
        Map<String, List<Position>> groups = new TreeMap<>();
        for (GroupListing listing : admin.listGroups().all().get()) {
            if (!isConsumerGroup(listing)) {
                continue;
            }

            List<Position> positions = new ArrayList<>();
            Map<TopicPartition, OffsetAndMetadata> offsets =
                    admin.listConsumerGroupOffsets(listing.groupId()).partitionsToOffsetAndMetadata().get();
            for (Map.Entry<TopicPartition, OffsetAndMetadata> offset : offsets.entrySet()) {
                if (offset.getValue() != null && indexes.containsKey(offset.getKey().topic())) {
                    positions.add(new Position(offset.getKey(), offset.getValue().offset(), offset.getValue().metadata()));
                }
            }
            if (!positions.isEmpty()) {
                groups.put(listing.groupId(), positions);
            }
        }

        out.writeInt(groups.size());
        for (Map.Entry<String, List<Position>> group : groups.entrySet()) {
            writeString(out, group.getKey());
            out.writeInt(group.getValue().size());
            for (Position position : group.getValue()) {
                out.writeInt(indexes.get(position.partition().topic()));
                out.writeInt(position.partition().partition());
                out.writeLong(position.offset());
                writeString(out, position.metadata() == null ? "" : position.metadata());
            }
        }
    }

    // whether a group keeps positions of the kind a consumer commits, which the
    // groups of share and streams consumers do not or keep more than
    static boolean isConsumerGroup(GroupListing listing) {
        Optional<GroupType> type = listing.type();
        return type.isEmpty() || type.get() == GroupType.CLASSIC || type.get() == GroupType.CONSUMER;
    }

    static long writeMessages(KafkaConsumer<byte[], byte[]> consumer, Map<TopicPartition, Long> ends,
            DataOutputStream out, Map<String, Integer> indexes) throws Exception {
        Map<TopicPartition, Long> starts = consumer.beginningOffsets(ends.keySet());
        Set<TopicPartition> left = new HashSet<>();
        for (Map.Entry<TopicPartition, Long> end : ends.entrySet()) {
            if (starts.get(end.getKey()) < end.getValue()) {
                left.add(end.getKey());
            }
        }

        consumer.assign(left);
        consumer.seekToBeginning(left);

        long count = 0;
        long moved = System.nanoTime();
        Map<TopicPartition, Long> positions = new HashMap<>();
        while (!left.isEmpty()) {
            for (ConsumerRecord<byte[], byte[]> message : consumer.poll(Duration.ofSeconds(1))) {
                TopicPartition partition = new TopicPartition(message.topic(), message.partition());
                if (message.offset() >= ends.get(partition)) {
                    continue;
                }

                out.writeByte(RECORD);
                out.writeInt(indexes.get(message.topic()));
                out.writeInt(message.partition());
                out.writeLong(message.offset());
                out.writeLong(message.timestamp());
                writeBytes(out, message.key());
                writeBytes(out, message.value());
                Header[] headers = message.headers().toArray();
                out.writeInt(headers.length);
                for (Header header : headers) {
                    writeString(out, header.key());
                    writeBytes(out, header.value());
                }
                count++;
            }

            // the position rather than the last message, since what a partition
            // ends in may be nothing a consumer is given
            for (TopicPartition partition : List.copyOf(left)) {
                long position = consumer.position(partition);
                if (!Long.valueOf(position).equals(positions.put(partition, position))) {
                    moved = System.nanoTime();
                }
                if (position >= ends.get(partition)) {
                    left.remove(partition);
                    consumer.pause(List.of(partition));
                }
            }

            if (System.nanoTime() - moved > PATIENCE.toNanos()) {
                throw new Refused("the service stopped answering with " + left.size() + " partitions left to read");
            }
        }
        return count;
    }

    // ---- import

    static void importDump(Admin admin, InputStream stdin) throws Exception {
        Path dump = Files.createTempFile("import", ".dump");
        Files.copy(stdin, dump, StandardCopyOption.REPLACE_EXISTING);
        check(dump);

        List<String> busy = new ArrayList<>();
        for (GroupListing listing : admin.listGroups().all().get()) {
            Optional<GroupState> state = listing.groupState();
            if (state.isPresent() && state.get() != GroupState.EMPTY && state.get() != GroupState.DEAD) {
                busy.add(listing.groupId());
            }
        }
        if (!busy.isEmpty()) {
            busy.sort(null);
            throw new Refused("consumer groups are connected to the service: " + String.join(", ", busy)
                    + "\nstop the apps using them and import again. Nothing was changed");
        }

        Path kept = Files.createTempFile("kept", ".dump");
        try (OutputStream out = Files.newOutputStream(kept)) {
            export(admin, out);
        }

        try {
            load(admin, dump);
        } catch (Exception e) {
            System.err.println("unable to import, putting back the data the service had: " + describe(e));
            load(admin, kept);
            throw new Refused("the import failed and the service has the data it had before");
        }
    }

    // reads a dump through to its end, so that one that is not a dump, or not all
    // of one, is refused before anything is replaced
    static void check(Path dump) throws Exception {
        try (Reader reader = new Reader(dump)) {
            while (reader.next() != null) {
                // only read
            }
        } catch (IOException e) {
            throw new Refused("the dump cannot be read, so nothing was changed: " + describe(e));
        }
    }

    static void load(Admin admin, Path dump) throws Exception {
        try (Reader reader = new Reader(dump)) {
            deleteTopics(admin, topicNames(admin));
            deleteGroups(admin);
            createTopics(admin, reader.topics);
            Map<TopicPartition, TreeMap<Long, Long>> moved = sendMessages(reader);
            setPositions(admin, reader.groups, moved);
            applySettings(admin, reader.topics);
        }
    }

    static void applySettings(Admin admin, List<Topic> topics) throws Exception {
        Map<ConfigResource, Collection<AlterConfigOp>> changes = new HashMap<>();
        for (Topic topic : topics) {
            List<AlterConfigOp> operations = new ArrayList<>();
            for (String name : LOADING.keySet()) {
                if (!topic.configs().containsKey(name)) {
                    operations.add(new AlterConfigOp(new ConfigEntry(name, null), AlterConfigOp.OpType.DELETE));
                }
            }
            topic.configs().forEach((name, value) ->
                    operations.add(new AlterConfigOp(new ConfigEntry(name, value), AlterConfigOp.OpType.SET)));
            changes.put(new ConfigResource(ConfigResource.Type.TOPIC, topic.name()), operations);
        }
        admin.incrementalAlterConfigs(changes).all().get();
    }

    static void deleteTopics(Admin admin, Collection<String> names) throws Exception {
        for (Map.Entry<String, KafkaFuture<Void>> topic :
                admin.deleteTopics(names).topicNameValues().entrySet()) {
            try {
                topic.getValue().get();
            } catch (ExecutionException e) {
                if (!(e.getCause() instanceof UnknownTopicOrPartitionException)) {
                    throw e;
                }
            }
        }
    }

    static void deleteGroups(Admin admin) throws Exception {
        List<String> groups = new ArrayList<>();
        for (GroupListing listing : admin.listGroups().all().get()) {
            if (isConsumerGroup(listing)) {
                groups.add(listing.groupId());
            }
        }
        // the server drops a group by itself once the topics it read are gone
        for (KafkaFuture<Void> group : admin.deleteConsumerGroups(groups).deletedGroups().values()) {
            try {
                group.get();
            } catch (ExecutionException e) {
                if (!(e.getCause() instanceof GroupIdNotFoundException)) {
                    throw e;
                }
            }
        }
    }

    // an app that is still writing has the server make its topic again the moment
    // it is deleted, with the server's settings rather than the dump's, so one that
    // is there already is deleted again
    static void createTopics(Admin admin, List<Topic> topics) throws Exception {
        long deadline = System.nanoTime() + PATIENCE.toNanos();
        for (Topic topic : topics) {
            while (true) {
                try {
                    NewTopic made = new NewTopic(topic.name(), topic.partitions(), (short) 1).configs(LOADING);
                    admin.createTopics(List.of(made)).all().get();
                    break;
                } catch (ExecutionException e) {
                    if (!(e.getCause() instanceof TopicExistsException) || System.nanoTime() > deadline) {
                        throw e;
                    }
                    deleteTopics(admin, List.of(topic.name()));
                }
            }
        }
    }

    // sends every message, and returns where the ones a group's position is at
    // ended up. A partition starts again from nothing, and the messages retention
    // or compaction had taken out of it leave no gap
    static Map<TopicPartition, TreeMap<Long, Long>> sendMessages(Reader reader) throws Exception {
        Map<TopicPartition, TreeMap<Long, Long>> moved = new ConcurrentHashMap<>();
        Map<TopicPartition, TreeMap<Long, Boolean>> wanted = new HashMap<>();
        for (List<Position> positions : reader.groups.values()) {
            for (Position position : positions) {
                wanted.computeIfAbsent(position.partition(), p -> new TreeMap<>()).put(position.offset(), true);
            }
        }

        Properties properties = clientProperties();
        properties.put("acks", "all");
        properties.put("enable.idempotence", "true");
        properties.put("compression.type", "gzip");
        properties.put("linger.ms", "20");
        properties.put("batch.size", "262144");
        properties.put("max.request.size", String.valueOf(MAX_REQUEST_BYTES));
        properties.put("buffer.memory", String.valueOf(MAX_REQUEST_BYTES));

        AtomicReference<Exception> failure = new AtomicReference<>();
        try (KafkaProducer<byte[], byte[]> producer =
                new KafkaProducer<>(properties, new ByteArraySerializer(), new ByteArraySerializer())) {
            Message message;
            while ((message = reader.next()) != null && failure.get() == null) {
                // the positions up to this message that no earlier one was at
                List<Long> reached = new ArrayList<>();
                TreeMap<Long, Boolean> left = wanted.get(message.partition());
                while (left != null && !left.isEmpty() && left.firstKey() <= message.offset()) {
                    reached.add(left.pollFirstEntry().getKey());
                }

                TopicPartition partition = message.partition();
                producer.send(
                        new ProducerRecord<>(partition.topic(), partition.partition(), message.timestamp(),
                                message.key(), message.value(), message.headers()),
                        (metadata, exception) -> {
                            if (exception != null) {
                                failure.compareAndSet(null, exception);
                                return;
                            }
                            TreeMap<Long, Long> offsets = moved.computeIfAbsent(partition, p -> new TreeMap<>());
                            for (long offset : reached) {
                                offsets.put(offset, metadata.offset());
                            }
                        });
            }
            producer.flush();
        }
        if (failure.get() != null) {
            throw failure.get();
        }
        return moved;
    }

    static void setPositions(Admin admin, Map<String, List<Position>> groups,
            Map<TopicPartition, TreeMap<Long, Long>> moved) throws Exception {
        Set<TopicPartition> partitions = new HashSet<>();
        groups.values().forEach(positions -> positions.forEach(position -> partitions.add(position.partition())));
        if (partitions.isEmpty()) {
            return;
        }

        Map<TopicPartition, Long> ends;
        try (KafkaConsumer<byte[], byte[]> consumer =
                new KafkaConsumer<>(clientProperties(), new ByteArrayDeserializer(), new ByteArrayDeserializer())) {
            ends = consumer.endOffsets(partitions);
        }

        for (Map.Entry<String, List<Position>> group : groups.entrySet()) {
            Map<TopicPartition, OffsetAndMetadata> offsets = new HashMap<>();
            for (Position position : group.getValue()) {
                // one with no message at or after it had read everything
                Long offset = moved.getOrDefault(position.partition(), new TreeMap<>()).get(position.offset());
                offsets.put(position.partition(), new OffsetAndMetadata(
                        offset == null ? ends.get(position.partition()) : offset, position.metadata()));
            }
            admin.alterConsumerGroupOffsets(group.getKey(), offsets).all().get();
        }
    }

    // ---- the dump

    // reads a dump: its topics and groups as it is opened, then each message
    static class Reader implements AutoCloseable {
        final DataInputStream in;
        final List<Topic> topics = new ArrayList<>();
        final Map<String, List<Position>> groups = new TreeMap<>();
        long count = 0;

        Reader(Path dump) throws IOException {
            in = new DataInputStream(new BufferedInputStream(new GZIPInputStream(Files.newInputStream(dump), 65536), 65536));
            if (!MAGIC.equals(readString(in, 64))) {
                throw new IOException("it is not an export of a kafka service");
            }

            int topicCount = in.readInt();
            for (int i = 0; i < topicCount; i++) {
                String name = readString(in, MAX_VALUE_BYTES);
                int partitions = in.readInt();
                Map<String, String> configs = new TreeMap<>();
                int configCount = in.readInt();
                for (int j = 0; j < configCount; j++) {
                    String key = readString(in, MAX_VALUE_BYTES);
                    configs.put(key, readString(in, MAX_VALUE_BYTES));
                }
                topics.add(new Topic(name, partitions, configs));
            }

            int groupCount = in.readInt();
            for (int i = 0; i < groupCount; i++) {
                String group = readString(in, MAX_VALUE_BYTES);
                List<Position> positions = new ArrayList<>();
                int positionCount = in.readInt();
                for (int j = 0; j < positionCount; j++) {
                    TopicPartition partition = partition();
                    long offset = in.readLong();
                    positions.add(new Position(partition, offset, readString(in, MAX_VALUE_BYTES)));
                }
                groups.put(group, positions);
            }
        }

        TopicPartition partition() throws IOException {
            int topic = in.readInt();
            int partition = in.readInt();
            if (topic < 0 || topic >= topics.size()) {
                throw new IOException("it names a topic it does not hold");
            }
            return new TopicPartition(topics.get(topic).name(), partition);
        }

        // the next message, or null once there are no more
        Message next() throws IOException {
            int kind = in.readByte();
            if (kind == END) {
                if (in.readLong() != count) {
                    throw new IOException("it does not hold every message it should");
                }
                // reads on into the gzip trailer, which has the checksum of it all
                if (in.read() != -1) {
                    throw new IOException("it holds more than one dump");
                }
                return null;
            }
            if (kind != RECORD) {
                throw new IOException("it is damaged");
            }

            TopicPartition partition = partition();
            long offset = in.readLong();
            long timestamp = in.readLong();
            byte[] key = readBytes(in, MAX_VALUE_BYTES);
            byte[] value = readBytes(in, MAX_VALUE_BYTES);
            int headerCount = in.readInt();
            List<Header> headers = new ArrayList<>();
            for (int i = 0; i < headerCount; i++) {
                String name = readString(in, MAX_VALUE_BYTES);
                headers.add(new RecordHeader(name, readBytes(in, MAX_VALUE_BYTES)));
            }
            count++;
            return new Message(partition, offset, timestamp, key, value, headers);
        }

        @Override
        public void close() throws IOException {
            in.close();
        }
    }

    static void writeString(DataOutputStream out, String value) throws IOException {
        writeBytes(out, value.getBytes(StandardCharsets.UTF_8));
    }

    // a message's key or value may be missing, which is not the same as empty
    static void writeBytes(DataOutputStream out, byte[] value) throws IOException {
        out.writeInt(value == null ? -1 : value.length);
        if (value != null) {
            out.write(value);
        }
    }

    static String readString(DataInputStream in, int limit) throws IOException {
        byte[] value = readBytes(in, limit);
        if (value == null) {
            throw new IOException("it is damaged");
        }
        return new String(value, StandardCharsets.UTF_8);
    }

    static byte[] readBytes(DataInputStream in, int limit) throws IOException {
        int length = in.readInt();
        if (length == -1) {
            return null;
        }
        if (length < 0 || length > limit) {
            throw new IOException("it is damaged");
        }
        byte[] value = in.readNBytes(length);
        if (value.length != length) {
            throw new EOFException("it was cut short");
        }
        return value;
    }
}
